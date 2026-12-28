// Package httpapi turns HTTP requests into calls to the other packages and
// their results into the responses described in docs/openapi.yaml.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// requestTimeout covers waiting for a database connection plus all queries.
const requestTimeout = 5 * time.Second

const maxBodyBytes = 64 << 10

// The interfaces below are what this package needs from other packages. In Go the caller declares the interface, and types such as
// hold.Service satisfy it without mentioning it.
type Events interface {
	List(ctx context.Context) ([]event.Event, error)
	Get(ctx context.Context, eventID uuid.UUID) (event.Event, error)
	SeatMap(ctx context.Context, eventID uuid.UUID) (event.SeatMap, error)
}

type Holds interface {
	CreateOnce(ctx context.Context, key string, eventID, userID uuid.UUID, seatIDs []int64) (h hold.Hold, replayed bool, err error)
	Get(ctx context.Context, userID, holdID uuid.UUID) (hold.Hold, error)
	Release(ctx context.Context, userID, holdID uuid.UUID) error
}

type Payments interface {
	Checkout(ctx context.Context, key string, userID, holdID uuid.UUID) (c payment.Checkout, replayed bool, err error)
}

type Webhooks interface {
	Receive(ctx context.Context, body []byte, signature string) error
}

type Auth interface {
	SignIn(ctx context.Context, email string) (auth.User, error)
	User(ctx context.Context, id uuid.UUID) (auth.User, error)
	NewSession(userID uuid.UUID) string
	VerifySession(session string) (uuid.UUID, error)
}

type Queue interface {
	Join(ctx context.Context, eventID, userID uuid.UUID) (waitroom.Status, error)
	Poll(ctx context.Context, eventID, userID uuid.UUID, ticket string) (waitroom.Status, error)
	Leave(ctx context.Context, eventID, userID uuid.UUID) error
}

type Admissions interface {
	CheckAdmission(token string, eventID, userID uuid.UUID) error
}

type Seats interface {
	Watch(ctx context.Context, eventID uuid.UUID) (*seatmap.Viewer, error)
}

// Deps is everything the handlers use.
type Deps struct {
	Logger   *slog.Logger
	Events   Events
	Seats    Seats
	Holds    Holds
	Payments Payments
	Webhooks Webhooks
	Auth     Auth
	Queue    Queue
	// Admissions decides who may hold seats. It works while Redis is down.
	Admissions Admissions
	// PingPostgres and PingRedis return nil if they get an answer.
	PingPostgres, PingRedis func(context.Context) error
	// SecureCookies makes browsers send cookies only over HTTPS.
	SecureCookies bool
}

// server embeds Deps, so handlers can write s.Holds instead of s.deps.Holds.
type server struct{ Deps }

// New returns the handler for the whole API.
func New(deps Deps) http.Handler {
	s := &server{deps}

	r := chi.NewRouter()
	r.Use(withRequestID, s.logRequests, s.recoverPanics)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, errNotFound)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, errMethodNotAllowed)
	})

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Get("/readyz", s.readyz)
	r.Route("/api", func(r chi.Router) {
		r.Use(withTimeout(requestTimeout))
		r.Use(s.refuseOtherSites, limitBody)

		r.Get("/events", s.listEvents)
		r.Get("/events/{event_id}", s.getEvent)
		r.Get("/events/{event_id}/seats", s.getSeats)
		r.Post("/session", s.createSession)

		r.Group(func(r chi.Router) {
			r.Use(s.requireUser)
			r.Get("/session", s.getSession)
			r.Delete("/session", s.deleteSession)
			r.Post("/events/{event_id}/queue", s.joinQueue)
			r.Get("/events/{event_id}/queue", s.pollQueue)
			r.Delete("/events/{event_id}/queue", s.leaveQueue)
			r.Post("/events/{event_id}/holds", s.createHold)
			r.Get("/holds/{hold_id}", s.getHold)
			r.Delete("/holds/{hold_id}", s.releaseHold)
			r.Post("/holds/{hold_id}/checkout", s.startCheckout)
		})
	})
	// Outside the group above, because it has no time limit.
	r.With(s.refuseOtherSites, limitBody).Get("/api/events/{event_id}/seats/stream", s.streamSeats)
	// Stripe has no session. It proves itself with a signature on the body.
	r.With(withTimeout(requestTimeout), limitBody).Post("/webhooks/stripe", s.stripeWebhook)
	return r
}

// pathID reads an id from the URL. A malformed one can't exist, so it is
// reported as not found.
func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.UUID{}, errNotFound
	}
	return id, nil
}

func (s *server) listEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.Events.List(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]any{"events": events})
}

func (s *server) getEvent(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	e, err := s.Events.Get(r.Context(), eventID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, e)
}

func (s *server) getSeats(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	seatMap, err := s.Events.SeatMap(r.Context(), eventID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, seatMap)
}
