package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// demo is the timeline of a sale of 1,000 seconds, with one look a second. Each
// failure starts at 200, 400, 600 or 800 and is repaired 20 seconds later. A
// counter stands still from then until some seconds after the repair.
func demo(change func(second int, e *entry)) []entry {
	start := time.Unix(1_000_000, 0)
	queue, sales := queueState{Waiting: 2000}, salesState{Free: 2000, Paying: 5}
	var timeline []entry
	answered := 0
	for s := range 1000 {
		at := start.Add(time.Duration(s) * time.Second)
		for i, f := range failures {
			switch s {
			case 200 * (i + 1):
				timeline = append(timeline, entry{At: at, Mark: f.name + "-broken"})
			case 200*(i+1) + 20:
				timeline = append(timeline, entry{At: at, Mark: f.name + "-repaired"})
			}
		}
		answered++
		sales.Confirmed++
		sales.Free--
		if s < 400 || s >= 423 {
			sales.Webhooks++
		}
		if (s < 600 || s >= 625) && (s < 800 || s >= 822) {
			queue.Admitted++
			queue.Waiting--
		}
		q, sl := queue, sales
		e := entry{At: at.Add(time.Millisecond), Answered: answered, Queue: &q, Sales: &sl}
		if s >= 800 && s < 820 {
			e.Queue = nil // Redis is gone
		}
		if change != nil {
			change(s, &e)
		}
		timeline = append(timeline, e)
	}
	return timeline
}

func TestOutages(t *testing.T) {
	all := outages(demo(nil))
	require.Len(t, all, 4)
	back := func(i int) int { return int(all[i].back.Sub(all[i].broken).Seconds()) }
	require.Equal(t, 1, back(0), "the other instance answers")
	require.Equal(t, 23, back(1))
	require.Equal(t, 25, back(2))
	require.Equal(t, 22, back(3), "looks without an answer from Redis don't count")
	require.Equal(t, 20, int(all[1].repaired.Sub(all[1].broken).Seconds()))
	require.Equal(t, 23, all[1].during, "one booking a second, without webhooks")
	require.Positive(t, all[3].after)
	require.Positive(t, all[3].waiting)
}

func TestCheckFailures(t *testing.T) {
	cases := map[string]struct {
		change  func(second int, e *entry)
		outcome string // of one shopper
		failed  []string
	}{
		"all is well":                  {nil, "found_no_seats", nil},
		"webhooks still arrive":        {func(s int, e *entry) { e.Sales.Webhooks = s }, "", []string{checkHit}},
		"nobody was waiting":           {func(_ int, e *entry) { e.Queue = &queueState{Admitted: e.Answered} }, "", []string{checkHit}},
		"nobody is let in ever again":  {func(s int, e *entry) { clampAdmitted(s, 800, 2000, e) }, "", []string{checkRecovered}},
		"it takes a minute to recover": {func(s int, e *entry) { clampAdmitted(s, 800, 880, e) }, "", []string{checkRecovered}},
		"nothing is sold at the end": {func(s int, e *entry) {
			e.Sales.Confirmed = min(e.Sales.Confirmed, 700)
		}, "", []string{checkRecovered}},
		"a shopper was never confirmed": {nil, "never_confirmed", []string{checkAnswered}},
		"checkout failed for good":      {nil, "checkout_answered_502", []string{checkAnswered}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := cleanRun()
			r.serverErrors = 0.01 // expected while Redis is gone
			if c.outcome != "" {
				r.shoppers[3].Outcome = c.outcome
			}
			r.timeline = demo(c.change)
			r.outages = outages(r.timeline)
			var failed []string
			for _, result := range check(r) {
				if len(result.problems) > 0 {
					failed = append(failed, result.name)
				}
			}
			require.Equal(t, c.failed, failed)
		})
	}

	// Without the marks, nothing shows that anything was broken.
	r := cleanRun()
	r.timeline = []entry{{At: time.Now()}}
	r.outages = outages(r.timeline)
	require.Len(t, checkFailures(r)[0].problems, 4)
}

func clampAdmitted(s, from, to int, e *entry) {
	if e.Queue != nil && s >= from && s < to {
		e.Queue.Admitted = 0
	}
}

func TestWriteFailures(t *testing.T) {
	var out bytes.Buffer
	timeline := demo(nil)
	writeFailures(&out, timeline, outages(timeline))
	for _, want := range []string{
		" 0:00     1999       1       1        1999  ####",
		" 6:39  >>> nginx refuses all webhooks\n",
		"13:20        ?       ?",
		"25.0 s",
	} {
		require.Contains(t, out.String(), want)
	}
	writeFailures(&out, timeline[:1], outages(timeline[:1])) // the demo was cut short
}

// The watcher reads the real queue and database.
func TestWatch(t *testing.T) {
	pool, rdb := testdb.Pool(t), testdb.Redis(t)
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 3)
	room := waitroom.NewRoom(rdb, pool, waitroom.NewTokens(bytes.Repeat([]byte("k"), 32)), slog.New(slog.DiscardHandler))
	for _, user := range testdb.NewUsers(t, pool, 5) {
		_, err := room.Join(t.Context(), eventID, user)
		require.NoError(t, err)
	}
	works := true
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !works {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer api.Close()

	dir := t.TempDir()
	file, err := os.Create(filepath.Join(dir, "timeline.jsonl"))
	require.NoError(t, err)
	defer file.Close()
	w := newWatcher(pool, room, eventID, api.URL, file)
	require.NoError(t, w.look(t.Context()))
	res := httptest.NewRecorder()
	w.handler().ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/marks/redis-broken", nil))
	require.Equal(t, http.StatusOK, res.Code)
	works = false
	require.NoError(t, rdb.Close())
	require.NoError(t, w.look(t.Context()))

	timeline, err := readTimeline(dir)
	require.NoError(t, err)
	require.Len(t, timeline, 3)
	// The rate of 100 a minute lets in two at once.
	require.Equal(t, &queueState{Waiting: 3, Admitted: 2}, timeline[0].Queue)
	require.Equal(t, 3, timeline[0].Sales.Free)
	require.Equal(t, "redis-broken", timeline[1].Mark)
	require.Nil(t, timeline[2].Queue)
	require.Equal(t, 1, timeline[2].Answered)
	require.Equal(t, 1, timeline[2].Unanswered)

	// A demo that recorded nothing must not pass as a normal load test.
	require.NoError(t, os.Truncate(file.Name(), 0))
	_, err = readTimeline(dir)
	require.Error(t, err)
}
