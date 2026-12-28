package httpapi

import "net/http"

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
	s.writeJSON(w, r, http.StatusOK, b)
}
