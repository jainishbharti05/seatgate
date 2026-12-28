// Package seatmap tells everyone who looks at an event which seats change. Each
// api instance reads the seats of an event 4 times a second while someone is
// watching it, no matter how many are. docs/adr/0009 says why it doesn't use
// Redis for this.
package seatmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	readInterval = 250 * time.Millisecond
	readTimeout  = 2 * time.Second
)

var (
	ErrEventNotFound = errors.New("event not found")
	// ErrStopped means that this process is shutting down.
	ErrStopped = errors.New("seat map stopped")
)

// Message is one server-sent event. Its data is SeatStates in docs/openapi.yaml.
type Message struct {
	Event string // snapshot has every seat, delta only those that changed
	Data  []byte
}

// Source says which seats an event has and who can still get them.
type Source interface {
	SeatStates(ctx context.Context, eventID uuid.UUID) ([]store.SeatStatesRow, error)
	EventExists(ctx context.Context, eventID uuid.UUID) (bool, error)
}

// Hub has one feed for each event that someone is watching.
type Hub struct {
	ctx    context.Context
	source Source
	logger *slog.Logger

	mu    sync.Mutex // guards feeds and the viewers in them
	feeds map[uuid.UUID]*feed
}

// NewHub returns a Hub that reads the seats from Postgres. See NewHubFrom.
func NewHub(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) *Hub {
	return NewHubFrom(ctx, store.New(pool), logger)
}

// NewHubFrom returns a Hub that works until ctx is cancelled. Go advises against
// keeping a context in a struct, but a feed outlives the request that starts it.
func NewHubFrom(ctx context.Context, source Source, logger *slog.Logger) *Hub {
	return &Hub{ctx: ctx, source: source, logger: logger, feeds: map[uuid.UUID]*feed{}}
}

// feed is what one event's viewers share.
type feed struct {
	ctx     context.Context
	stop    context.CancelFunc
	viewers int

	started chan struct{} // closed after the first read
	err     error         // why that read failed. Set before started is closed.
	latest  atomic.Pointer[version]
}

// version is the state of all seats after a change. It is never modified, so
// viewers can use it without a lock.
type version struct {
	number   int
	seats    []store.SeatStatesRow
	delta    []byte        // what changed since the version before
	snapshot func() []byte // built when the first viewer needs it
	replaced chan struct{} // closed when there is a newer version
}

// Viewer is one open page.
type Viewer struct {
	hub     *Hub
	eventID uuid.UUID
	feed    *feed
	seen    *version // nil before the first message
	close   sync.Once
}

// Watch starts watching an event. The caller must call Close at the end.
func (h *Hub) Watch(ctx context.Context, eventID uuid.UUID) (*Viewer, error) {
	if h.ctx.Err() != nil {
		return nil, ErrStopped
	}
	h.mu.Lock()
	f, ok := h.feeds[eventID]
	if !ok {
		f = &feed{started: make(chan struct{})}
		f.ctx, f.stop = context.WithCancel(h.ctx)
		h.feeds[eventID] = f
		go h.run(f, eventID)
	}
	f.viewers++
	h.mu.Unlock()

	v := &Viewer{hub: h, eventID: eventID, feed: f}
	select {
	case <-f.started:
		if f.err != nil {
			v.Close()
			return nil, f.err
		}
		return v, nil
	case <-ctx.Done():
		v.Close()
		return nil, ctx.Err()
	}
}

// Close ends the feed if this was its last viewer.
func (v *Viewer) Close() {
	v.close.Do(func() {
		v.hub.mu.Lock()
		defer v.hub.mu.Unlock()
		v.feed.viewers--
		if v.feed.viewers == 0 {
			v.hub.remove(v.eventID, v.feed)
		}
	})
}

// remove needs h.mu. A new feed may already have taken the place of f.
func (h *Hub) remove(eventID uuid.UUID, f *feed) {
	f.stop()
	if h.feeds[eventID] == f {
		delete(h.feeds, eventID)
	}
}

// Next waits for the next change. The first call returns every seat at once.
// So does a call after the viewer missed something, for example because the
// connection is slow. There is no backlog that could grow.
func (v *Viewer) Next(ctx context.Context) (Message, error) {
	if v.seen != nil {
		select {
		case <-v.seen.replaced:
		case <-ctx.Done():
			return Message{}, ctx.Err()
		case <-v.feed.ctx.Done():
			return Message{}, ErrStopped
		}
	}
	before, now := v.seen, v.feed.latest.Load()
	v.seen = now
	if before != nil && now.number == before.number+1 {
		return Message{Event: "delta", Data: now.delta}, nil
	}
	return Message{Event: "snapshot", Data: now.snapshot()}, nil
}

// run reads the seats until the feed is stopped.
func (h *Hub) run(f *feed, eventID uuid.UUID) {
	seats, err := h.firstRead(f.ctx, eventID)
	if err != nil {
		f.err = err
		h.mu.Lock()
		h.remove(eventID, f) // so the next viewer tries again
		h.mu.Unlock()
		close(f.started)
		return
	}
	f.latest.Store(newVersion(0, seats, nil))
	close(f.started)

	ticker := time.NewTicker(readInterval)
	defer ticker.Stop()
	failing := false
	for {
		select {
		case <-f.ctx.Done():
			return
		case <-ticker.C:
		}
		seats, err := h.read(f.ctx, eventID)
		if f.ctx.Err() != nil {
			return
		}
		if err != nil {
			// Viewers keep what they have. Holding a seat checks the truth anyway.
			if !failing {
				h.logger.Error("live seat map can't be read, trying again", "event_id", eventID, "error", err)
			}
			failing = true
			continue
		}
		if failing {
			h.logger.Info("live seats are back", "event_id", eventID)
			failing = false
		}
		f.publish(seats)
	}
}

func (h *Hub) read(ctx context.Context, eventID uuid.UUID) ([]store.SeatStatesRow, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	return h.source.SeatStates(ctx, eventID)
}

func (h *Hub) firstRead(ctx context.Context, eventID uuid.UUID) ([]store.SeatStatesRow, error) {
	seats, err := h.read(ctx, eventID)
	exists := len(seats) > 0
	if err == nil && !exists {
		ctx, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		exists, err = h.source.EventExists(ctx, eventID)
	}
	switch {
	case h.ctx.Err() != nil:
		return nil, ErrStopped
	case err != nil:
		return nil, fmt.Errorf("read seat states: %w", err)
	case !exists:
		return nil, ErrEventNotFound
	}
	return seats, nil
}

// publish makes a new version if anything changed. The query sorts by seat, and
// an event keeps its seats, so the same index is the same seat.
func (f *feed) publish(seats []store.SeatStatesRow) {
	old := f.latest.Load()
	number, changed := old.number+1, []store.SeatStatesRow{}
	if len(seats) != len(old.seats) {
		number++ // seats were added, so skip a number and everyone gets a snapshot
	} else {
		for i, seat := range seats {
			if seat != old.seats[i] {
				changed = append(changed, seat)
			}
		}
		if len(changed) == 0 {
			return
		}
	}
	f.latest.Store(newVersion(number, seats, encode(changed)))
	close(old.replaced)
}

func newVersion(number int, seats []store.SeatStatesRow, delta []byte) *version {
	return &version{
		number: number, seats: seats, delta: delta,
		snapshot: sync.OnceValue(func() []byte { return encode(seats) }),
		replaced: make(chan struct{}),
	}
}

func encode(seats []store.SeatStatesRow) []byte {
	pairs := make([][2]any, len(seats))
	for i, seat := range seats {
		pairs[i] = [2]any{seat.SeatID, seat.State}
	}
	// Numbers and strings can always be encoded.
	data, _ := json.Marshal(map[string]any{"seats": pairs})
	return data
}
