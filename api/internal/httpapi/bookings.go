package httpapi

import (
	"net/http"

	"github.com/jainishbharti05/seatgate/api/internal/booking"
)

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
	s.writeBooking(w, r, b, err)
}

func (s *server) cancelBooking(w http.ResponseWriter, r *http.Request) {
	bookingID, err := pathID(r, "booking_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	b, err := s.Cancellations.Cancel(r.Context(), userID(r), bookingID)
	s.writeBooking(w, r, b, err)
}

func (s *server) writeBooking(w http.ResponseWriter, r *http.Request, b booking.Booking, err error) {
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	// Whoever has the codes gets in, so no copy stays in the browser's cache.
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, r, http.StatusOK, b)
}
