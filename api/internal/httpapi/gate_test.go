package httpapi_test

import (
	"net/http"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/gate"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

func TestTheAdminScansTickets(t *testing.T) {
	pool := testdb.Pool(t)
	c := office(t, pool, testdb.Redis(t))
	eventID, seats := newEvent(t, pool)
	otherEvent, _ := newEvent(t, pool)
	ticketID := testdb.SellSeat(t, pool, eventID, seats[1])
	scan := func(eventID uuid.UUID, id, code string) gate.Answer {
		t.Helper()
		res := c.do("POST", "/api/admin/events/"+eventID.String()+"/scans", `{"id":"`+id+`","code":"`+code+`"}`)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
		return decode[gate.Answer](t, res)
	}
	code := ticketCodes.Code(ticketID)
	path := "/api/admin/events/" + eventID.String() + "/scans"
	body := `{"id":"` + uuid.New().String() + `","code":"` + code + `"}`
	requireError(t, c.do("POST", path, body), http.StatusUnauthorized, "unauthenticated")
	require.Equal(t, http.StatusNoContent, c.do("POST", adminSession, rightLogin).Code)

	require.Equal(t, gate.OtherEvent, scan(otherEvent, uuid.New().String(), code).Result)
	require.Equal(t, gate.NotValid, scan(eventID, uuid.New().String(), "0000 0000 0000 0000").Result)
	first := uuid.New().String()
	admitted := scan(eventID, first, ticket.Spaced(code))
	require.Equal(t, gate.Admitted, admitted.Result)
	require.Equal(t, &gate.Seat{Section: "Floor", Row: "A", Number: 2}, admitted.Seat)
	require.Equal(t, admitted, scan(eventID, first, code))
	require.Equal(t, gate.AlreadyUsed, scan(eventID, uuid.New().String(), code).Result)

	for _, bad := range []string{"", "{}", `{"code":"` + code + `"}`, `{"id":"1","code":"` + code + `"}`} {
		requireError(t, c.do("POST", path, bad), http.StatusBadRequest, "invalid_request")
	}
	requireError(t, c.do("POST", "/api/admin/events/nothing/scans", body), http.StatusNotFound, "not_found")
}
