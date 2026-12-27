package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jainishbharti05/seatgate/api/internal/event"
)

// apiError is an error with a public code and message.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.code }

var (
	errNotFound         = &apiError{http.StatusNotFound, "not_found", "There is nothing here."}
	errMethodNotAllowed = &apiError{http.StatusMethodNotAllowed, "method_not_allowed", "This method is not supported here."}
	errUnavailable      = &apiError{http.StatusServiceUnavailable, "unavailable", "The service is busy. Please try again shortly."}
	errInternal         = &apiError{http.StatusInternalServerError, "internal", "Something went wrong on our side."}
)

// toAPIError is the one place that decides which HTTP answer an error gets.
func toAPIError(err error) *apiError {
	var known *apiError
	switch {
	case errors.As(err, &known):
		return known
	case errors.Is(err, event.ErrNotFound):
		return errNotFound
	case isUnavailable(err):
		return errUnavailable
	default:
		return errInternal
	}
}

// isUnavailable reports whether Postgres was too slow, unreachable or shutting
// down, as opposed to rejecting a query because of a bug.
func isUnavailable(err error) bool {
	var connectErr *pgconn.ConnectError
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &connectErr) ||
		errors.As(err, &netErr) ||
		errors.Is(err, io.ErrUnexpectedEOF) { // the connection dropped during a query
		return true
	}
	// 57P01 to 57P03 mean the server is stopping or starting. 53300 means it
	// has no connections left.
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) &&
		(strings.HasPrefix(pgErr.Code, "57P") || pgErr.Code == "53300")
}

func (s *server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	id := requestID(r.Context())
	if errors.Is(r.Context().Err(), context.Canceled) {
		// The client went away, so nobody will read an answer.
		s.logger.Debug("client disconnected", "request_id", id)
		return
	}
	e := toAPIError(err)
	if e.status >= http.StatusInternalServerError {
		s.logger.Error("request failed", "request_id", id, "error", err)
	}
	if e.status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "2")
	}
	s.writeJSON(w, r, e.status, map[string]any{"error": map[string]string{
		"code": e.code, "message": e.message, "request_id": id,
	}})
}

func (s *server) writeJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.logger.Warn("write response", "request_id", requestID(r.Context()), "error", err)
	}
}
