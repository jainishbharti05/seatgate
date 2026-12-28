package httpapi

import (
	"errors"
	"net/http"
	"uuid"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

const adminCookie = "sg_admin"

// requireAdmin lets only the signed-in admin through.
func (s *server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(adminCookie)
		if err != nil {
			s.writeError(w, r, auth.ErrNoSession)
			return
		}
		if err := s.Admin.VerifySession(cookie.Value); err != nil {
			s.writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) createAdminSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	session, err := s.Admin.SignIn(body.Username, body.Password)
	if err != nil {
		s.Logger.WarnContext(r.Context(), "admin sign-in refused", "request_id", requestID(r.Context()), "address", clientAddress(r))
		s.writeError(w, r, err)
		return
	}
	s.setAdminCookie(w, session, int(auth.AdminSessionLifetime.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

// getAdminSession answers only if requireAdmin lets the request through.
func (s *server) getAdminSession(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteAdminSession(w http.ResponseWriter, _ *http.Request) {
	s.setAdminCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) setAdminCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminCookie,
		Value:    value,
		Path:     "/api/admin",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) createEvent(w http.ResponseWriter, r *http.Request) {
	var body event.New
	if err := readJSON(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	e, created, err := s.Events.Create(r.Context(), body)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	s.writeJSON(w, r, status, e)
}

func (s *server) updateEvent(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var body struct {
		AdmitPerMinute *int32 `json:"admit_per_minute"`
	}
	if err := readJSON(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	if body.AdmitPerMinute == nil {
		s.writeError(w, r, invalidRequest("admit_per_minute is missing."))
		return
	}
	e, err := s.Events.SetRate(r.Context(), eventID, *body.AdmitPerMinute)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.Logger.InfoContext(r.Context(), "admission rate changed", "request_id", requestID(r.Context()), "event_id", eventID, "admit_per_minute", e.AdmitPerMinute)
	s.writeJSON(w, r, http.StatusOK, e)
}

// getStats shows the sales even while Redis is down, because they come from
// Postgres. Only the numbers of the queue are missing then.
func (s *server) getStats(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	sales, err := s.Events.Sales(r.Context(), eventID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	stats := struct {
		QueueLength    *int             `json:"queue_length"` // nil becomes null
		AdmittedActive *int             `json:"admitted_active"`
		AdmitPerMinute int32            `json:"admit_per_minute"`
		Seats          event.SeatCounts `json:"seats"`
		RevenueCents   int64            `json:"revenue_cents"`
		RedisAvailable bool             `json:"redis_available"`
	}{AdmitPerMinute: sales.AdmitPerMinute, Seats: sales.Seats, RevenueCents: sales.RevenueCents}

	counts, err := s.Queue.Counts(r.Context(), eventID)
	switch {
	case err == nil:
		stats.QueueLength, stats.AdmittedActive, stats.RedisAvailable = &counts.Waiting, &counts.Admitted, true
	case !errors.Is(err, waitroom.ErrUnavailable):
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, r, http.StatusOK, stats)
}

// scanTicket answers 200 also when someone must not get in, because the question
// was answered. An error means that the gate still doesn't know.
func (s *server) scanTicket(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var body struct {
		ID   uuid.UUID `json:"id"`
		Code *string   `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	if body.ID == (uuid.UUID{}) || body.Code == nil {
		s.writeError(w, r, invalidRequest("A scan needs an id and a code."))
		return
	}
	answer, err := s.Gate.Scan(r.Context(), eventID, body.ID, *body.Code)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	// Not the code, because it would let someone in.
	s.Logger.InfoContext(r.Context(), "ticket scanned", "request_id", requestID(r.Context()), "event_id", eventID, "result", answer.Result)
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, r, http.StatusOK, answer)
}
