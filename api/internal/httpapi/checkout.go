package httpapi

import (
	"io"
	"net/http"
)

func (s *server) startCheckout(w http.ResponseWriter, r *http.Request) {
	holdID, err := pathID(r, "hold_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	key, err := idempotencyKey(r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	c, replayed, err := s.Payments.Checkout(r.Context(), key, userID(r), holdID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotency-Replayed", "true")
	}
	s.writeJSON(w, r, http.StatusOK, c)
}

func (s *server) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	// The signature covers these exact bytes, so they can't be parsed first.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeError(w, r, invalidRequest("The request body is too large or incomplete."))
		return
	}
	if err := s.Webhooks.Receive(r.Context(), body, r.Header.Get("Stripe-Signature")); err != nil {
		if toAPIError(err).status == http.StatusBadRequest {
			// Often a wrong secret or API version in the setup, which nobody
			// would notice, because payments still finish by polling.
			s.Logger.WarnContext(r.Context(), "webhook refused", "request_id", requestID(r.Context()), "error", err)
		}
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}
