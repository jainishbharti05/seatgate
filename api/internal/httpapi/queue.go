package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// pingTimeout is short, because no answer is an answer here.
const pingTimeout = time.Second

func (s *server) joinQueue(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	status, err := s.Queue.Join(r.Context(), eventID, userID(r))
	s.writeQueueStatus(w, r, status, err)
}

func (s *server) pollQueue(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	status, err := s.Queue.Poll(r.Context(), eventID, userID(r), r.Header.Get("X-Queue-Ticket"))
	s.writeQueueStatus(w, r, status, err)
}

func (s *server) writeQueueStatus(w http.ResponseWriter, r *http.Request, status waitroom.Status, err error) {
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store") // it has a token for one person
	s.writeJSON(w, r, http.StatusOK, status)
}

func (s *server) leaveQueue(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := s.Queue.Leave(r.Context(), eventID, userID(r)); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readyz says what this instance can reach. Without Redis it still sells to
// people who were admitted, so only a missing Postgres makes it fail.
func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pingTimeout)
	defer cancel()
	state := func(ping func(context.Context) error) string {
		if ping(ctx) != nil {
			return "down"
		}
		return "ok"
	}
	var postgres, redis string
	var pings sync.WaitGroup
	pings.Go(func() { postgres = state(s.PingPostgres) })
	pings.Go(func() { redis = state(s.PingRedis) })
	pings.Wait()

	status := http.StatusOK
	if postgres != "ok" {
		status = http.StatusServiceUnavailable
	}
	s.writeJSON(w, r, status, map[string]string{"postgres": postgres, "redis": redis})
}
