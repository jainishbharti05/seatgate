package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

const (
	watchAddr = ":9100"
	// watchInterval is also how exact the times in the report are.
	watchInterval = 250 * time.Millisecond
	// watchTimeout is how long one reading may take while something is broken.
	watchTimeout = time.Second
)

// watcher looks at a sale from the outside while loadtest/break.sh breaks parts
// of it, and writes one line for every look. break.sh tells it what it does, so
// every time in the report comes from the same clock.
type watcher struct {
	pool    *pgxpool.Pool
	room    *waitroom.Room
	eventID uuid.UUID
	page    string // an address that nginx can only answer with an api instance

	mu                   sync.Mutex // guards what is below
	out                  *json.Encoder
	answered, unanswered int
}

// entry is one line of the timeline: a look at the sale, or a mark.
type entry struct {
	At   time.Time `json:"at"`
	Mark string    `json:"mark,omitempty"`
	// Requests for the event page so far.
	Answered   int `json:"answered"`
	Unanswered int `json:"unanswered"`
	// Nil if Redis or Postgres didn't answer.
	Queue *queueState `json:"queue,omitempty"`
	Sales *salesState `json:"sales,omitempty"`
}

type queueState struct {
	Waiting  int `json:"waiting"`
	Admitted int `json:"admitted"` // so far
}

type salesState struct {
	Free      int `json:"free"`      // seats
	Paying    int `json:"paying"`    // holds
	Confirmed int `json:"confirmed"` // bookings so far
	Webhooks  int `json:"webhooks"`  // stored so far, of all events
}

func newWatcher(pool *pgxpool.Pool, room *waitroom.Room, eventID uuid.UUID, api string, out io.Writer) *watcher {
	return &watcher{pool: pool, room: room, eventID: eventID, page: api + "/events/" + eventID.String(), out: json.NewEncoder(out)}
}

func (w *watcher) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /marks/{mark}", func(res http.ResponseWriter, r *http.Request) {
		if err := w.write(entry{Mark: r.PathValue("mark")}); err != nil {
			http.Error(res, err.Error(), http.StatusInternalServerError)
		}
	})
	return mux
}

// write adds the time while it holds the lock, so the lines are in order.
func (w *watcher) write(e entry) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	e.At, e.Answered, e.Unanswered = time.Now(), w.answered, w.unanswered
	return w.out.Encode(e)
}

// watch looks at the sale until ctx is cancelled.
func (w *watcher) watch(ctx context.Context) error {
	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	for {
		if err := w.look(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// look reads everything at the same time, so a part that is broken doesn't
// delay the others by more than its timeout.
func (w *watcher) look(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, watchTimeout)
	defer cancel()
	var e entry
	var answers bool
	var readings sync.WaitGroup
	readings.Go(func() { answers = w.pageAnswers(ctx) })
	readings.Go(func() {
		if n, err := w.room.Counts(ctx, w.eventID); err == nil {
			e.Queue = &queueState{Waiting: n.Waiting, Admitted: n.AdmittedTotal}
		}
	})
	readings.Go(func() {
		var s salesState
		err := w.pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM seats WHERE event_id = $1)
			     - (SELECT count(*) FROM seat_claims c JOIN holds h ON h.id = c.hold_id WHERE h.event_id = $1 AND c.live),
			       (SELECT count(*) FROM holds WHERE event_id = $1 AND status = 'paying'),
			       (SELECT count(*) FROM bookings WHERE event_id = $1 AND status = 'confirmed'),
			       (SELECT count(*) FROM webhook_events)`, w.eventID).Scan(&s.Free, &s.Paying, &s.Confirmed, &s.Webhooks)
		if err == nil {
			e.Sales = &s
		}
	})
	readings.Wait()

	w.mu.Lock()
	if answers {
		w.answered++
	} else {
		w.unanswered++
	}
	w.mu.Unlock()
	return w.write(e)
}

func (w *watcher) pageAnswers(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.page, nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	_, err = io.Copy(io.Discard, res.Body) // so the connection can be used again
	return err == nil && res.StatusCode == http.StatusOK
}

// serveWatch runs until ctx is cancelled.
func serveWatch(ctx context.Context, w *watcher) error {
	srv := &http.Server{Addr: watchAddr, Handler: w.handler(), ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { failed <- w.watch(ctx) }()
	err := <-failed // whichever ends first
	return errors.Join(err, srv.Close())
}
