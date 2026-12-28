package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
	"github.com/jainishbharti05/seatgate/api/internal/title"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// apiError is an error with a public code and message.
type apiError struct {
	status  int
	code    string
	message string
	details map[string]any // optional
	// retryAfter is when it makes sense to ask again. 0 means we can't tell.
	retryAfter time.Duration
}

func (e *apiError) Error() string { return e.code }

func newError(status int, code, message string) *apiError {
	return &apiError{status: status, code: code, message: message}
}

func tryLater(e *apiError, after time.Duration) *apiError {
	answer := *e // a copy, because everyone shares the original
	answer.retryAfter = after
	return &answer
}

func invalidRequest(message string) *apiError {
	return newError(http.StatusBadRequest, "invalid_request", message)
}

var (
	errNotFound         = newError(http.StatusNotFound, "not_found", "There is nothing here.")
	errMethodNotAllowed = newError(http.StatusMethodNotAllowed, "method_not_allowed", "This method is not supported here.")
	errCrossOrigin      = newError(http.StatusForbidden, "cross_origin", "Requests from other websites are not allowed.")
	errUnauthenticated  = newError(http.StatusUnauthorized, "unauthenticated", "Sign in first.")
	errInvalidCodeID    = invalidRequest("Ask for a code first.")
	errRateLimited      = newError(http.StatusTooManyRequests, "rate_limited", "That was too many requests in a short time. Wait a moment and try again.")
	errTooManyCodes     = newError(http.StatusTooManyRequests, "too_many_codes", "This address was sent 5 codes in the last hour. Use the newest one, or try again later.")
	errOverCapacity     = newError(http.StatusTooManyRequests, "over_capacity", "Too many people are booking right now. Wait a moment and try again.")
	errUnavailable      = tryLater(newError(http.StatusServiceUnavailable, "unavailable", "The service is busy. Please try again shortly."), 2*time.Second)
	errInternal         = newError(http.StatusInternalServerError, "internal", "Something went wrong on our side.")
)

// publicErrors says which HTTP answer the known errors of other packages get.
var publicErrors = []struct {
	err    error
	answer *apiError
}{
	{title.ErrNotFound, errNotFound},
	{event.ErrNotFound, errNotFound},
	{seatmap.ErrEventNotFound, errNotFound},
	{seatmap.ErrStopped, errUnavailable},
	{auth.ErrNoSession, errUnauthenticated},
	{auth.ErrWrongPassword, newError(http.StatusUnauthorized, "unauthenticated", "That username or password is wrong.")},
	{auth.ErrInvalidEmail, invalidRequest("That is not an email address.")},
	{auth.ErrWrongCode, newError(http.StatusUnprocessableEntity, "wrong_code", "That code is wrong. Check the newest email and try again.")},
	{auth.ErrCodeEnded, newError(http.StatusGone, "code_ended", "This code no longer works. Send a new one.")},
	{hold.ErrEventNotFound, errNotFound},
	{hold.ErrNotFound, errNotFound},
	{booking.ErrNotFound, errNotFound},
	{booking.ErrNotPaid, newError(http.StatusConflict, "not_paid", "This order is not paid, so there is nothing to cancel.")},
	{booking.ErrTooLate, newError(http.StatusConflict, "too_late_to_cancel", "Orders can be cancelled until 24 hours before the start.")},
	{booking.ErrTicketUsed, newError(http.StatusConflict, "ticket_used", "A ticket from this order was already used, so it can't be cancelled.")},
	{idempotency.ErrUnknownUser, errUnauthenticated},
	{hold.ErrInvalidSeats, invalidRequest("Pick at least one seat, and each seat only once.")},
	{hold.ErrTooManySeats, newError(http.StatusUnprocessableEntity, "too_many_seats", "That is more seats than one person can hold.")},
	{hold.ErrSeatLimit, newError(http.StatusUnprocessableEntity, "seat_limit", "That is more seats than one person can have for this event.")},
	{hold.ErrUnknownSeat, newError(http.StatusUnprocessableEntity, "unknown_seat", "This event has no such seat.")},
	{idempotency.ErrKeyReused, newError(http.StatusUnprocessableEntity, "idempotency_key_reused", "This idempotency key was used for a different request.")},
	{hold.ErrSeatsUnavailable, newError(http.StatusConflict, "seats_unavailable", "One or more of these seats was just taken.")},
	{hold.ErrHoldExists, newError(http.StatusConflict, "hold_exists", "You already hold seats for this event.")},
	{hold.ErrAlreadyBooked, newError(http.StatusConflict, "already_booked", "These seats are already booked.")},
	{payment.ErrHoldEnded, newError(http.StatusGone, "hold_ended", "Your hold ran out or was released. You have not been charged.")},
	{payment.ErrProvider, newError(http.StatusBadGateway, "payment_provider_error", "The payment could not be started. Your seats are still held, so please try again.")},
	{waitroom.ErrEventNotFound, errNotFound},
	{waitroom.ErrLobbyNotOpen, newError(http.StatusConflict, "lobby_not_open", "The waiting room has not opened yet.")},
	{waitroom.ErrSaleEnded, newError(http.StatusConflict, "sale_ended", "The sale for this event has ended.")},
	{waitroom.ErrNotQueued, newError(http.StatusNotFound, "not_queued", "You are not in the waiting room.")},
	{waitroom.ErrUnavailable, errUnavailable},
	{waitroom.ErrAdmissionRequired, newError(http.StatusForbidden, "admission_required", "Go through the waiting room first.")},
	{waitroom.ErrAdmissionExpired, newError(http.StatusForbidden, "admission_expired", "Your turn has ended. Join the waiting room again.")},
	{waitroom.ErrAdmissionInvalid, newError(http.StatusForbidden, "admission_invalid", "This admission is not for you or not for this event.")},
	{payment.ErrInvalidWebhook, invalidRequest("The signature is not valid.")},
}

// toAPIError is the one place that decides which HTTP answer an error gets.
func toAPIError(err error) *apiError {
	var known *apiError
	if errors.As(err, &known) {
		return known
	}
	var invalid event.InvalidError
	if errors.As(err, &invalid) {
		return invalidRequest(invalid.Error())
	}
	var tooMany *auth.TooManyCodesError
	if errors.As(err, &tooMany) {
		return tryLater(errTooManyCodes, tooMany.RetryAfter)
	}
	for _, public := range publicErrors {
		if !errors.Is(err, public.err) {
			continue
		}
		answer := *public.answer
		var exists *hold.ExistsError
		if errors.As(err, &exists) {
			answer.details = map[string]any{"hold_id": exists.HoldID}
		}
		var limit *hold.LimitError
		if errors.As(err, &limit) {
			answer.details = map[string]any{"limit": limit.Limit, "booked": limit.Booked}
		}
		return &answer
	}
	if isUnavailable(err) {
		return errUnavailable
	}
	return errInternal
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
		s.Logger.DebugContext(r.Context(), "client disconnected", "request_id", id)
		return
	}
	e := toAPIError(err)
	if code, ok := r.Context().Value(errorCodeKey{}).(*string); ok {
		*code = e.code
	}
	if e.status >= http.StatusInternalServerError {
		s.Logger.ErrorContext(r.Context(), "request failed", "request_id", id, "error", err)
	}
	if e.retryAfter > 0 {
		seconds := (e.retryAfter + time.Second - 1) / time.Second // rounded up
		w.Header().Set("Retry-After", strconv.Itoa(int(seconds)))
	}
	body := map[string]any{"code": e.code, "message": e.message, "request_id": id}
	if e.details != nil {
		body["details"] = e.details
	}
	s.writeJSON(w, r, e.status, map[string]any{"error": body})
}

// readJSON reads the request body, which must be one JSON value and no more
// than maxBodyBytes long.
func readJSON(r *http.Request, into any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return invalidRequest("The request body is too large or incomplete.")
	}
	if err := json.Unmarshal(body, into); err != nil {
		return invalidRequest("The request body is not the expected JSON.")
	}
	return nil
}

func (s *server) writeJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.Logger.WarnContext(r.Context(), "write response", "request_id", requestID(r.Context()), "error", err)
	}
}
