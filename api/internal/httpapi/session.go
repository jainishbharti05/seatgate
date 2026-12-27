package httpapi

import (
	"context"
	"net/http"
	"uuid"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
)

const sessionCookie = "sg_session"

type userIDKey struct{}

// requireUser lets only signed-in users through. It checks the cookie's
// signature and expiry, which needs no database.
func (s *server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil {
			s.writeError(w, r, auth.ErrNoSession)
			return
		}
		id, err := s.Auth.VerifySession(cookie.Value)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, id)))
	})
}

// userID is only for handlers behind requireUser.
func userID(r *http.Request) uuid.UUID {
	return r.Context().Value(userIDKey{}).(uuid.UUID)
}

func (s *server) createSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
	}
	if err := readJSON(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	user, err := s.Auth.SignIn(r.Context(), body.Email)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.setSessionCookie(w, s.Auth.NewSession(user.ID), int(auth.SessionLifetime.Seconds()))
	s.writeJSON(w, r, http.StatusOK, user)
}

func (s *server) getSession(w http.ResponseWriter, r *http.Request) {
	user, err := s.Auth.User(r.Context(), userID(r))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, user)
}

func (s *server) deleteSession(w http.ResponseWriter, _ *http.Request) {
	s.setSessionCookie(w, "", -1) // a negative age deletes the cookie
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true, // page scripts can't read it
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}
