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

	"github.com/jainishbharti05/seatgate/api/internal/event"
)

// requestTimeout covers waiting for a database connection plus all queries.
const requestTimeout = 5 * time.Second

// SeatMapReader is what this package needs from event.Service. In Go the
// caller declares the interface, and event.Service satisfies it without
// mentioning it.
type SeatMapReader interface {
	SeatMap(ctx context.Context, eventID uuid.UUID) (event.SeatMap, error)
}

type server struct {
	logger *slog.Logger
	events SeatMapReader
}

// New returns the handler for the whole API.
func New(logger *slog.Logger, events SeatMapReader) http.Handler {
	s := &server{logger: logger, events: events}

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
		r.Get("/events/{event_id}/seats", s.getSeats)
	})
	return r
}

func (s *server) getSeats(w http.ResponseWriter, r *http.Request) {
	eventID, err := uuid.Parse(chi.URLParam(r, "event_id"))
	if err != nil {
		s.writeError(w, r, errNotFound)
		return
	}
	seatMap, err := s.events.SeatMap(r.Context(), eventID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, seatMap)
}
