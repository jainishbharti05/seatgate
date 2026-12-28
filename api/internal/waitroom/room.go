package waitroom

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	mathrand "math/rand/v2"
	"strconv"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	// eventFreshness is how long an event is used without reading it again, so
	// polls don't reach Postgres. It is also how late a new rate can arrive.
	eventFreshness   = 5 * time.Second
	eventReadTimeout = 2 * time.Second
)

// Status is the QueueStatus schema in docs/openapi.yaml.
type Status struct {
	Status string `json:"status"` // waiting or admitted

	Position    int `json:"position,omitempty"`
	QueueLength int `json:"queue_length,omitempty"`
	// Nil while the sale has not opened or admissions are paused.
	EstimatedWaitSeconds *int   `json:"estimated_wait_seconds,omitempty"`
	PollAfterMS          int    `json:"poll_after_ms,omitempty"`
	Ticket               string `json:"ticket,omitempty"`

	AdmissionToken     string    `json:"admission_token,omitempty"`
	AdmissionExpiresAt time.Time `json:"admission_expires_at,omitzero"`
}

// Room is the waiting room as visitors see it. The api uses it.
type Room struct {
	rdb     *redis.Client
	queries *store.Queries
	tokens  *Tokens
	logger  *slog.Logger

	reads  singleflight.Group // many polls at once cause one read
	mu     sync.Mutex         // guards events and what they point to
	events map[uuid.UUID]*knownEvent
}

type knownEvent struct {
	store.Event
	readAt time.Time
	epoch  string // the last one seen in Redis
}

func NewRoom(rdb *redis.Client, pool *pgxpool.Pool, tokens *Tokens, logger *slog.Logger) *Room {
	return &Room{rdb: rdb, queries: store.New(pool), tokens: tokens, logger: logger, events: map[uuid.UUID]*knownEvent{}}
}

// Join gives the user a place, or returns the one they have. If there is spare
// capacity and nobody is ahead, they are admitted at once.
func (r *Room) Join(ctx context.Context, eventID, userID uuid.UUID) (Status, error) {
	e, err := r.event(ctx, eventID)
	if err != nil {
		return Status{}, err
	}
	switch now := time.Now(); {
	case now.Before(e.LobbyOpensAt):
		return Status{}, ErrLobbyNotOpen
	case !now.Before(e.StartsAt):
		return Status{}, ErrSaleEnded
	}
	return r.visit(ctx, e, userID, "join", "")
}

// Poll returns the user's position or their admission. The ticket can be empty.
// It is used only if Redis has lost its data since the ticket was made.
func (r *Room) Poll(ctx context.Context, eventID, userID uuid.UUID, ticket string) (Status, error) {
	e, err := r.event(ctx, eventID)
	if err != nil {
		return Status{}, err
	}
	if !time.Now().Before(e.StartsAt) {
		return Status{}, ErrNotQueued
	}
	return r.visit(ctx, e, userID, "poll", ticket)
}

// Leave gives up the user's place. An admission stays valid.
func (r *Room) Leave(ctx context.Context, eventID, userID uuid.UUID) error {
	k := keys(eventID)
	_, err := r.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.ZRem(ctx, k[0], userID.String())
		p.ZRem(ctx, k[1], userID.String())
		return nil
	})
	if err != nil {
		return unavailable(err)
	}
	return nil
}

// Counts is how many people a waiting room has at the moment.
type Counts struct {
	Waiting  int // with those who closed the page, until they reach the front
	Admitted int // whose admission is still valid
	// AdmittedTotal only grows, unless Redis loses its data.
	AdmittedTotal int
}

// Counts is for the admin and the metrics. An event nobody has queued for has zeros.
func (r *Room) Counts(ctx context.Context, eventID uuid.UUID) (Counts, error) {
	n, err := countScript.Run(ctx, r.rdb, keys(eventID)).Int64Slice()
	if err != nil {
		return Counts{}, unavailable(err)
	}
	if len(n) != 3 {
		return Counts{}, fmt.Errorf("count script returned %d values", len(n))
	}
	return Counts{Waiting: int(n[0]), Admitted: int(n[1]), AdmittedTotal: int(n[2])}, nil
}

// Ping returns nil if Redis answers.
func (r *Room) Ping(ctx context.Context) error {
	if err := r.rdb.Ping(ctx).Err(); err != nil {
		return unavailable(err)
	}
	return nil
}

func (r *Room) visit(ctx context.Context, e store.Event, userID uuid.UUID, mode, ticket string) (Status, error) {
	var ticketEpoch, ticketScore string
	if ticket != "" {
		ticketEpoch, ticketScore = r.tokens.parseTicket(ticket, e.ID, userID)
	}
	answer, err := visitScript.Run(ctx, r.rdb, keys(e.ID),
		userID.String(), mode, r.tokens.lobbyScore(e.ID, userID), e.SaleStartsAt.UnixMilli(), e.AdmitPerMinute,
		admissionLifetime.Milliseconds(), absentAfter.Milliseconds(),
		ticketEpoch, ticketScore, rand.Text()).StringSlice()
	if err != nil {
		return Status{}, unavailable(err)
	}
	if len(answer) != 5 {
		return Status{}, fmt.Errorf("visit script returned %d values", len(answer))
	}
	r.noticeEpoch(e.ID, answer[4])

	switch answer[0] {
	case "admitted":
		return r.admitted(e, userID, answer[1])
	case "waiting":
		return r.waiting(e, userID, answer[1], answer[2], answer[3], answer[4])
	default:
		return Status{}, ErrNotQueued
	}
}

func (r *Room) admitted(e store.Event, userID uuid.UUID, untilMS string) (Status, error) {
	ms, err := strconv.ParseInt(untilMS, 10, 64)
	if err != nil {
		return Status{}, fmt.Errorf("read end of admission: %w", err)
	}
	// Whole seconds, like the expiry inside the token.
	expires := time.UnixMilli(ms).UTC().Truncate(time.Second)
	token, err := r.tokens.NewAdmission(e.ID, userID, expires)
	if err != nil {
		return Status{}, fmt.Errorf("sign admission token: %w", err)
	}
	return Status{Status: "admitted", AdmissionToken: token, AdmissionExpiresAt: expires}, nil
}

func (r *Room) waiting(e store.Event, userID uuid.UUID, score, position, length, epoch string) (Status, error) {
	s := Status{Status: "waiting"}
	var err1, err2, err3 error
	s.Position, err1 = strconv.Atoi(position)
	s.QueueLength, err2 = strconv.Atoi(length)
	s.Ticket, err3 = r.tokens.newTicket(e.ID, userID, e.SaleStartsAt.Add(24*time.Hour), epoch, score)
	if err := errors.Join(err1, err2, err3); err != nil {
		return Status{}, fmt.Errorf("describe place in queue: %w", err)
	}

	untilSale := max(0, time.Until(e.SaleStartsAt))
	pause := 15 * time.Second
	if e.AdmitPerMinute > 0 {
		queue := time.Duration(s.Position) * time.Minute / time.Duration(e.AdmitPerMinute)
		if untilSale == 0 {
			seconds := int((queue + time.Second - 1) / time.Second) // rounded up
			s.EstimatedWaitSeconds = &seconds
		}
		pause = pollAfter(untilSale + queue)
	}
	// Up to a fifth more, so people who joined together don't ask together.
	s.PollAfterMS = int((pause + mathrand.N(pause/5)).Milliseconds())
	return s, nil
}

func pollAfter(wait time.Duration) time.Duration {
	switch {
	case wait < time.Minute:
		return 2 * time.Second
	case wait < 5*time.Minute:
		return 5 * time.Second
	default:
		return 15 * time.Second
	}
}

// event returns an event that was read at most eventFreshness ago. If Postgres
// doesn't answer, the last known version has to do, so people keep their place.
func (r *Room) event(ctx context.Context, id uuid.UUID) (store.Event, error) {
	r.mu.Lock()
	known, ok := r.events[id]
	if ok && time.Since(known.readAt) < eventFreshness {
		defer r.mu.Unlock()
		return known.Event, nil
	}
	r.mu.Unlock()

	v, err, _ := r.reads.Do(id.String(), func() (any, error) {
		// Others wait for this read too, so it goes on if this visitor leaves.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), eventReadTimeout)
		defer cancel()
		e, err := r.queries.GetEvent(ctx, id)

		r.mu.Lock()
		defer r.mu.Unlock()
		known, ok := r.events[id]
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			delete(r.events, id)
			return store.Event{}, ErrEventNotFound
		case err != nil && !ok:
			return store.Event{}, fmt.Errorf("read event: %w", err)
		case err != nil:
			r.logger.Warn("waiting room uses an old version of the event", "event_id", id, "error", err)
		case !ok:
			known = &knownEvent{Event: e.Event}
			r.events[id] = known
		default:
			known.Event = e.Event
		}
		known.readAt = time.Now()
		return known.Event, nil
	})
	if err != nil {
		return store.Event{}, err
	}
	return v.(store.Event), nil
}

// noticeEpoch logs when Redis has lost the queue since the last visit.
func (r *Room) noticeEpoch(eventID uuid.UUID, epoch string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	known, ok := r.events[eventID]
	if !ok || known.epoch == epoch {
		return
	}
	if known.epoch != "" {
		r.logger.Warn("Redis lost the queue, tickets restore it", "event_id", eventID)
	}
	known.epoch = epoch
}
