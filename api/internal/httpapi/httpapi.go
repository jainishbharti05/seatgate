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
)

// requestTimeout covers waiting for a database connection plus all queries.
const requestTimeout = 5 * time.Second

const maxBodyBytes = 64 << 10

// Events, Holds and Auth are what this package needs from event.Service,
// hold.Service and auth.Service. In Go the caller declares the interface, and
// those types satisfy it without mentioning it.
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

type Auth interface {
	SignIn(ctx context.Context, email string) (auth.User, error)
	User(ctx context.Context, id uuid.UUID) (auth.User, error)
	NewSession(userID uuid.UUID) string
	VerifySession(session string) (uuid.UUID, error)
}

// Deps is everything the handlers use.
type Deps struct {
	Logger *slog.Logger
	Events Events
	Holds  Holds
	Auth   Auth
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
			r.Post("/events/{event_id}/holds", s.createHold)
			r.Get("/holds/{hold_id}", s.getHold)
			r.Delete("/holds/{hold_id}", s.releaseHold)
		})
	})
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
