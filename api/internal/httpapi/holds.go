package httpapi

import "net/http"

// The limits of idempotency_keys.key in the database.
const minKeyLength, maxKeyLength = 8, 255

func idempotencyKey(r *http.Request) (string, error) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < minKeyLength || len(key) > maxKeyLength {
		return "", invalidRequest("The Idempotency-Key header must have 8 to 255 characters.")
	}
	return key, nil
}

func (s *server) createHold(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	// Checked before anything else, so people who skip the queue cost nothing.
	if err := s.Admissions.CheckAdmission(r.Header.Get("X-Admission-Token"), eventID, userID(r)); err != nil {
		s.writeError(w, r, err)
		return
	}
	key, err := idempotencyKey(r)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	var body struct {
		SeatIDs []int64 `json:"seat_ids"`
	}
	if err := readJSON(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}

	h, replayed, err := s.Holds.CreateOnce(r.Context(), key, eventID, userID(r), body.SeatIDs)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotency-Replayed", "true")
	}
	s.writeJSON(w, r, http.StatusCreated, h)
}

func (s *server) getHold(w http.ResponseWriter, r *http.Request) {
	holdID, err := pathID(r, "hold_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	h, err := s.Holds.Get(r.Context(), userID(r), holdID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, h)
}

func (s *server) releaseHold(w http.ResponseWriter, r *http.Request) {
	holdID, err := pathID(r, "hold_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := s.Holds.Release(r.Context(), userID(r), holdID); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
