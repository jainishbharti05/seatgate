package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

// latencies are the measurements of loadtest/shopper.js, in the order of a
// purchase.
var latencies = []struct{ metric, name string }{
	{"seat_map_ms", "Load the seat map"},
	{"sign_in_ms", "Sign in"},
	{"queue_ms", "Join the waiting room or ask for the place"},
	{"hold_ms", "Hold seats"},
	{"checkout_ms", "Start checkout (*)"},
	{"confirm_ms", "Card accepted to booking confirmed (*)"},
}

func write(out io.Writer, r run, k6 summary, results []result, machine, commit string) {
	sold, kept := 0, 0
	for _, b := range r.bookings {
		if !b.Canceled {
			sold += len(b.SeatIDs)
			kept++
		}
	}
	outcomes := map[string]int{}
	for _, s := range r.shoppers {
		outcomes[s.Outcome]++
	}

	fmt.Fprintf(out, "\n%d shoppers, %d of %d seats sold in %d bookings, %s\n", r.users, sold, r.seats, kept,
		(time.Duration(k6.State.Milliseconds) * time.Millisecond).Round(time.Second))
	fmt.Fprintf(out, "Commit %s on %s, with k6 on the same machine\n\n", commit, machine)

	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(table, "Milliseconds\tp50\tp95\tp99\tmax\trequests\t")
	for _, l := range latencies {
		v := func(field string) float64 { return k6.value(l.metric, field) }
		fmt.Fprintf(table, "%s\t%.1f\t%.1f\t%.1f\t%.1f\t%.0f\t\n", l.name, v("med"), v("p(95)"), v("p(99)"), v("max"), v("count"))
	}
	if r.canceling {
		v := func(field string) float64 { return k6.value("cancel_ms", field) }
		fmt.Fprintf(table, "Cancel a booking\t%.1f\t%.1f\t%.1f\t%.1f\t%.0f\t\n", v("med"), v("p(95)"), v("p(99)"), v("max"), v("count"))
	}
	d := r.live.DelayMS
	fmt.Fprintf(table, "Held seat shown on other pages\t%.1f\t%.1f\t%.1f\t%.1f\t%.0f\t\n", d["med"], d["p(95)"], d["p(99)"], d["max"], d["count"])
	table.Flush()
	fmt.Fprintln(out, "(*) includes the 200 to 800 ms that fakepay takes for each answer")

	// Every request to the api is an entry in this rate.
	requests := k6.value("server_errors", "passes") + k6.value("server_errors", "fails")
	fmt.Fprintf(out, "\n%.0f requests, %.0f per second. %.3f%% failed on our side.\n",
		requests, requests/max(1, k6.State.Milliseconds/1000), 100*r.serverErrors)
	fmt.Fprintf(out, "%d live seat maps were opened, and %d connections were lost.\n", r.live.Pages, r.live.Lost)
	if waited := k6.value("waited_ms", "count"); waited > 0 {
		fmt.Fprintf(out, "%.0f shoppers waited in line, half of them more than %.0f s and the longest %.0f s.\n",
			waited, k6.value("waited_ms", "med")/1000, k6.value("waited_ms", "max")/1000)
	}
	fmt.Fprintf(out, "%.0f holds were refused because someone else was faster.\n", k6.value("seats_unavailable", "count"))
	if r.canceling {
		fmt.Fprintf(out, "%d bookings were canceled, and %d of their seats were sold again.\n", len(r.bookings)-kept, r.soldAgain())
	}
	fmt.Fprintf(out, "The sweeper ended the slowest expired hold after %d ms.\n", r.slowestRelease.Milliseconds())
	for _, outcome := range slices.Sorted(maps.Keys(outcomes)) {
		fmt.Fprintf(out, "  %5d %s\n", outcomes[outcome], outcome)
	}
	if r.timeline != nil {
		writeFailures(out, r.timeline, r.outages)
		fmt.Fprintln(out, "\nThe audit queries in Postgres found:")
		for _, a := range r.audits {
			fmt.Fprintf(out, "  %5d %s\n", a.rows, strings.ToLower(a.finds[:1])+a.finds[1:])
		}
	}
	fmt.Fprintln(out)

	for _, result := range results {
		if len(result.problems) == 0 {
			fmt.Fprintln(out, "  ok  ", result.name)
			continue
		}
		fmt.Fprintln(out, "  FAIL", result.name)
		for i, problem := range result.problems {
			if i == 5 {
				fmt.Fprintf(out, "         and %d more\n", len(result.problems)-i)
				break
			}
			fmt.Fprintln(out, "        ", problem)
		}
	}
}
