package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"
)

// recoverWithin is how long the sale may take to go on after a repair. Work that
// a dead worker had begun is free again after 30 seconds, so this leaves room.
const recoverWithin = 35 * time.Second

// failures are what loadtest/break.sh does, in this order. For each it sends the
// marks NAME-broken and NAME-repaired.
var failures = []struct {
	name, title, repair string
	stops               string // what must work again
	// count only grows while that works. ok is false if it can't be read.
	count func(entry) (n int, ok bool)
	// silent means that nothing of it can happen before the repair.
	silent bool
}{
	{"api", "One of two api instances is killed", "It is started again", "the event page",
		func(e entry) (int, bool) { return e.Answered, true }, false},
	{"webhooks", "nginx refuses all webhooks", "Webhooks get through again", "webhooks",
		func(e entry) (int, bool) {
			if e.Sales == nil {
				return 0, false
			}
			return e.Sales.Webhooks, true
		}, true},
	{"worker", "The worker is killed during payments", "It is started again", "letting people in",
		countAdmitted, true},
	{"redis", "Redis is killed and started again", "Redis answers again", "letting people in",
		countAdmitted, false},
}

func countAdmitted(e entry) (int, bool) {
	if e.Queue == nil {
		return 0, false
	}
	return e.Queue.Admitted, true
}

// outage is what one failure did to the sale.
type outage struct {
	title, stops           string
	broken, repaired, back time.Time // zero if it never happened
	before, during, after  int       // confirmed bookings: until broken, until back, and later
	waiting, free, paying  int       // when it broke
	tooEarly               bool      // it went on before the repair, so nothing was broken
	unanswered             int       // requests for the event page, until back
}

func readTimeline(folder string) ([]entry, error) {
	file, err := os.Open(filepath.Join(folder, "timeline.jsonl"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var timeline []entry
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		var e entry
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("line %d, %q: %w", len(timeline)+1, lines.Text(), err)
		}
		timeline = append(timeline, e)
	}
	if len(timeline) == 0 && lines.Err() == nil {
		return nil, errors.New("it is empty")
	}
	return timeline, lines.Err()
}

// outages finds each failure in the timeline.
func outages(timeline []entry) []outage {
	var all []outage
	for _, f := range failures {
		o := outage{title: f.title, stops: f.stops}
		var state entry // the last look with an answer from both databases
		var last int
		var known bool // last was read after the failure
		var unanswered int
		for _, e := range timeline {
			switch {
			case e.Mark == f.name+"-broken":
				o.broken, unanswered = e.At, e.Unanswered
				if state.Queue != nil {
					o.waiting, o.free, o.paying, o.before = state.Queue.Waiting, state.Sales.Free, state.Sales.Paying, state.Sales.Confirmed
				}
			case e.Mark == f.name+"-repaired":
				o.repaired = e.At
			case e.Mark != "":
			case !o.broken.IsZero() && o.back.IsZero():
				// Two looks after the failure, because something from just
				// before it can show up in the first one.
				if n, ok := f.count(e); ok {
					if known && n > last {
						o.back = e.At
						o.tooEarly = f.silent && o.repaired.IsZero()
						o.unanswered = e.Unanswered - unanswered
					}
					last, known = n, true
				}
			}
			if e.Queue != nil && e.Sales != nil {
				state = e
			}
			if e.Sales == nil {
				continue
			}
			switch {
			case !o.back.IsZero():
				o.after = e.Sales.Confirmed - o.before - o.during
			case !o.broken.IsZero():
				o.during = e.Sales.Confirmed - o.before
			}
		}
		all = append(all, o)
	}
	return all
}

const (
	checkHit       = "Every failure hit a sale in progress"
	checkRecovered = "After every repair the sale went on within 35 seconds"
	checkAnswered  = "Nobody had to give up because something was broken"
)

// checkFailures replaces the limit on server errors, because some are expected
// while Redis is gone.
func checkFailures(r run) []result {
	var hit, recovered, answered []string
	for _, o := range r.outages {
		switch {
		case o.broken.IsZero() || o.repaired.IsZero():
			hit = append(hit, o.title+": this didn't happen")
			continue
		case o.waiting == 0 || o.free == 0 || o.paying == 0:
			hit = append(hit, fmt.Sprintf("%s: %d in line, %d paying, %d seats left", o.title, o.waiting, o.paying, o.free))
		case o.tooEarly:
			hit = append(hit, o.title+": it had no effect")
		}
		switch {
		case o.back.IsZero():
			recovered = append(recovered, o.title+": "+o.stops+" never worked again")
		case o.back.Sub(o.repaired) > recoverWithin:
			recovered = append(recovered, fmt.Sprintf("%s: %s", o.title, seconds(o.back.Sub(o.repaired))))
		case o.after == 0:
			recovered = append(recovered, o.title+": no booking was confirmed after it")
		}
	}
	for _, s := range r.shoppers {
		switch s.Outcome {
		case "could_not_sign_in", "never_admitted", "never_confirmed", "admission_refused":
		default:
			if !strings.Contains(s.Outcome, "_answered_") { // an unexpected status
				continue
			}
		}
		answered = append(answered, fmt.Sprintf("shopper %d: %s", s.Shopper, s.Outcome))
	}
	return []result{{checkHit, hit}, {checkRecovered, recovered}, {checkAnswered, answered}}
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.1f s", max(0, d).Seconds()) }

// writeFailures shows the sale over time, and then what each failure did.
func writeFailures(out io.Writer, timeline []entry, all []outage) {
	const every = 10 * time.Second
	const barWidth = 40
	titles := map[string]string{}
	for _, f := range failures {
		titles[f.name+"-broken"], titles[f.name+"-repaired"] = f.title, f.repair
	}
	longest := 1
	for _, e := range timeline {
		if e.Queue != nil {
			longest = max(longest, e.Queue.Waiting)
		}
	}

	fmt.Fprintln(out, "\n Time  In line  Let in  Booked  Seats left")
	var next time.Duration
	for _, e := range timeline {
		since := e.At.Sub(timeline[0].At)
		clock := fmt.Sprintf("%2d:%02d", int(since.Minutes()), int(since.Seconds())%60)
		if e.Mark != "" {
			fmt.Fprintf(out, "%s  >>> %s\n", clock, titles[e.Mark])
			continue
		}
		if since < next {
			continue
		}
		next += every
		waiting, admitted, confirmed, free, bar := "?", "?", "?", "?", ""
		if e.Queue != nil {
			waiting, admitted = fmt.Sprint(e.Queue.Waiting), fmt.Sprint(e.Queue.Admitted)
			bar = strings.Repeat("#", (e.Queue.Waiting*barWidth+longest-1)/longest)
		}
		if e.Sales != nil {
			confirmed, free = fmt.Sprint(e.Sales.Confirmed), fmt.Sprint(e.Sales.Free)
		}
		line := fmt.Sprintf("%s  %7s  %6s  %6s  %10s  %s", clock, waiting, admitted, confirmed, free, bar)
		fmt.Fprintln(out, strings.TrimRight(line, " "))
	}

	fmt.Fprintln(out)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "What broke\tRepaired after\tWatched\tWorks again after\tAfter the repair\tBooked meanwhile\tPage failed")
	for _, o := range all {
		if o.broken.IsZero() || o.repaired.IsZero() || o.back.IsZero() {
			fmt.Fprintf(table, "%s\t-\t%s\t-\t-\t-\t-\n", o.title, o.stops)
			continue
		}
		afterRepair := "before it"
		if o.back.After(o.repaired) {
			afterRepair = seconds(o.back.Sub(o.repaired))
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%d\t%d times\n", o.title, seconds(o.repaired.Sub(o.broken)), o.stops,
			seconds(o.back.Sub(o.broken)), afterRepair, o.during, o.unanswered)
	}
	table.Flush()
	fmt.Fprintf(out, "The sale was checked every %d ms, so these times are only that exact.\n", watchInterval.Milliseconds())
}
