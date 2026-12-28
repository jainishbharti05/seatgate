package httpapi

import "net/http"

func (s *server) listBookings(w http.ResponseWriter, r *http.Request) {
	bookings, err := s.Bookings.List(r.Context(), userID(r))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]any{"bookings": bookings})
}

func (s *server) getBooking(w http.ResponseWriter, r *http.Request) {
	bookingID, err := pathID(r, "booking_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	b, err := s.Bookings.Get(r.Context(), userID(r), bookingID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	// Whoever has the codes gets in, so no copy stays in the browser's cache.
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, r, http.StatusOK, b)
}
