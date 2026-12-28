package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	pagesAddr = ":9000"
	// openTimeout is how long a page may wait for its first seats.
	openTimeout  = 20 * time.Second
	reconnectMin = 500 * time.Millisecond // like web/src/features/booking/liveSeats.ts
	reconnectMax = 2500 * time.Millisecond
	// stayOpen pages stay until the end, so there is something to compare with
	// Postgres when the sale is over.
	stayOpen = 20
)

// pages is the live seat map in the browser of every shopper. k6 can't read
// server-sent events, so its shoppers open their streams here and ask which
// seats their page shows. Those questions don't reach the system under test.
type pages struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	eventID uuid.UUID
	stream  string // the address of the stream
	client  *http.Client

	mu     sync.Mutex
	open   map[string]*page // by shopper
	all    []*page          // also those that were closed
	parsed map[string][]seatState
}

type seatState struct {
	id    int64
	state string
}

func (s *seatState) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &[2]any{&s.id, &s.state})
}

// page is one open event page.
type page struct {
	close context.CancelFunc
	ready chan struct{} // closed when the first seats are there

	mu      sync.Mutex
	seats   map[int64]string
	changes []change
	lost    int // connections
}

type change struct {
	seatState
	at time.Time
}

func newPages(ctx context.Context, pool *pgxpool.Pool, eventID uuid.UUID, api string) *pages {
	return &pages{
		ctx: ctx, pool: pool, eventID: eventID,
		stream: api + "/events/" + eventID.String() + "/seats/stream",
		// Without a limit on connections, and without a timeout, because
		// streams don't end.
		client: &http.Client{Transport: &http.Transport{}},
		open:   map[string]*page{}, parsed: map[string][]seatState{},
	}
}

func (p *pages) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("PUT /pages/{shopper}", p.openPage)
	mux.HandleFunc("GET /pages/{shopper}", p.showPage)
	mux.HandleFunc("DELETE /pages/{shopper}", p.closePage)
	mux.HandleFunc("GET /report", func(w http.ResponseWriter, r *http.Request) {
		report, err := p.report(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(report)
	})
	return mux
}

func (p *pages) openPage(w http.ResponseWriter, r *http.Request) {
	shopper := r.PathValue("shopper")
	p.mu.Lock()
	pg, ok := p.open[shopper]
	if !ok {
		ctx, cancel := context.WithCancel(p.ctx)
		pg = &page{close: cancel, ready: make(chan struct{}), seats: map[int64]string{}}
		p.open[shopper] = pg
		p.all = append(p.all, pg)
		go p.follow(ctx, pg)
	}
	p.mu.Unlock()

	select {
	case <-pg.ready:
		pg.show(w)
	case <-time.After(openTimeout):
		http.Error(w, "the stream sent no seats", http.StatusGatewayTimeout)
	case <-r.Context().Done():
	}
}

func (p *pages) showPage(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	pg, ok := p.open[r.PathValue("shopper")]
	p.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	pg.show(w)
}

func (p *pages) closePage(_ http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pg, ok := p.open[r.PathValue("shopper")]
	if !ok || slices.Index(p.all, pg) < stayOpen {
		return
	}
	pg.close()
	delete(p.open, r.PathValue("shopper"))
}

// show answers with what a shopper needs to choose.
func (pg *page) show(w http.ResponseWriter) {
	pg.mu.Lock()
	free, soldOut := []int64{}, true
	for id, state := range pg.seats {
		if state == "available" {
			free = append(free, id)
		}
		soldOut = soldOut && state == "sold"
	}
	pg.mu.Unlock()
	slices.Sort(free) // the best ones first, as in the event that createEvent makes
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"free": free, "sold_out": soldOut})
}

// follow reads the stream until the page is closed, and connects again when it
// breaks, like the web app.
func (p *pages) follow(ctx context.Context, pg *page) {
	for {
		p.read(ctx, pg)
		pause := time.NewTimer(reconnectMin + time.Duration(time.Now().UnixNano())%(reconnectMax-reconnectMin))
		select {
		case <-ctx.Done():
			pause.Stop()
			return
		case <-pause.C:
		}
		pg.mu.Lock()
		pg.lost++
		pg.mu.Unlock()
	}
}

func (p *pages) read(ctx context.Context, pg *page) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.stream, nil)
	if err != nil {
		return
	}
	res, err := p.client.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
			pg.receive(p.parse(data), time.Now())
		}
	}
}

// parse decodes each message once, because all pages get the same ones.
func (p *pages) parse(data string) []seatState {
	p.mu.Lock()
	defer p.mu.Unlock()
	if seats, ok := p.parsed[data]; ok {
		return seats
	}
	var body struct{ Seats []seatState }
	if err := json.Unmarshal([]byte(data), &body); err != nil {
		return nil // the comparison at the end notices it
	}
	if len(p.parsed) > 200 {
		clear(p.parsed)
	}
	p.parsed[data] = body.Seats
	return body.Seats
}

func (pg *page) receive(seats []seatState, at time.Time) {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	first := len(pg.seats) == 0
	for _, s := range seats {
		if pg.seats[s.id] != s.state {
			pg.seats[s.id] = s.state
			pg.changes = append(pg.changes, change{s, at})
		}
	}
	if first {
		close(pg.ready)
	}
}

// liveReport says how well the live seat map worked.
type liveReport struct {
	Pages int `json:"pages"`
	Lost  int `json:"lost_connections"`
	// Compared at the end with Postgres.
	Compared int `json:"compared"`
	Wrong    int `json:"wrong"`
	// From the moment a hold begins to the moment another page shows it.
	DelayMS map[string]float64 `json:"delay_ms"`
}

func (p *pages) report(ctx context.Context) (liveReport, error) {
	r := liveReport{}
	p.mu.Lock()
	all, open := slices.Clone(p.all), make([]*page, 0, len(p.open))
	for _, pg := range p.open {
		open = append(open, pg)
	}
	p.mu.Unlock()
	r.Pages, r.Compared = len(all), len(open)

	// Payments still finish now, so a page may be a moment behind.
	for try := 0; ; try++ {
		seats, err := store.New(p.pool).SeatStates(ctx, p.eventID)
		if err != nil {
			return r, fmt.Errorf("read seats: %w", err)
		}
		r.Wrong = 0
		for _, pg := range open {
			if !pg.shows(seats) {
				r.Wrong++
			}
		}
		if r.Wrong == 0 || try == 20 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	rows, err := p.pool.Query(ctx, `
		SELECT c.seat_id, h.created_at FROM holds h JOIN seat_claims c ON c.hold_id = h.id
		WHERE h.event_id = $1 ORDER BY h.created_at`, p.eventID)
	if err != nil {
		return r, fmt.Errorf("read holds: %w", err)
	}
	holds := map[int64][]time.Time{}
	var seatID int64
	var at time.Time
	if _, err := pgx.ForEachRow(rows, []any{&seatID, &at}, func() error {
		holds[seatID] = append(holds[seatID], at)
		return nil
	}); err != nil {
		return r, fmt.Errorf("read holds: %w", err)
	}
	var delays []float64
	for _, pg := range all {
		pg.mu.Lock()
		r.Lost += pg.lost
		delays = append(delays, heldDelays(pg.changes, holds)...)
		pg.mu.Unlock()
	}
	r.DelayMS = summarize(delays)
	return r, nil
}

func (pg *page) shows(seats []store.SeatStatesRow) bool {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	for _, s := range seats {
		if pg.seats[s.SeatID] != s.State {
			return false
		}
	}
	return len(seats) == len(pg.seats)
}

// heldDelays returns how many milliseconds after the start of a hold a page
// showed it, for every change from available to held that the page saw. The
// last hold before that moment is the one it shows.
func heldDelays(changes []change, holds map[int64][]time.Time) (delays []float64) {
	before := map[int64]string{}
	for _, c := range changes {
		if c.state == "held" && before[c.id] == "available" {
			started := holds[c.id]
			i, _ := slices.BinarySearchFunc(started, c.at, time.Time.Compare)
			if i > 0 {
				delays = append(delays, float64(c.at.Sub(started[i-1]).Microseconds())/1000)
			}
		}
		before[c.id] = c.state
	}
	return delays
}

// summarize uses the names that k6 gives to these values.
func summarize(values []float64) map[string]float64 {
	if len(values) == 0 {
		return map[string]float64{}
	}
	slices.Sort(values)
	at := func(share float64) float64 { return values[int(share*float64(len(values)-1))] }
	return map[string]float64{"med": at(0.5), "p(95)": at(0.95), "p(99)": at(0.99), "max": at(1), "count": float64(len(values))}
}

// servePages runs until ctx is cancelled.
func servePages(ctx context.Context, pool *pgxpool.Pool, eventID uuid.UUID, api string) error {
	srv := &http.Server{Addr: pagesAddr, Handler: newPages(ctx, pool, eventID, api).handler(), ReadHeaderTimeout: 5 * time.Second}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// readLiveReport asks the pages program, which is still running.
func readLiveReport(ctx context.Context, url string) (r liveReport, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/report", nil)
	if err != nil {
		return r, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return r, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return r, fmt.Errorf("the pages program answered %s", res.Status)
	}
	return r, json.NewDecoder(res.Body).Decode(&r)
}
