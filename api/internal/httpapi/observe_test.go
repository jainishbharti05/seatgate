package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"

	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/testotel"
)

func TestBookingRequestsAreCountedByResult(t *testing.T) {
	testotel.Start()
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	counted := func(operation, result, code string) float64 {
		n, _ := testotel.Value(t, "seatgate.booking.requests",
			attribute.String("operation", operation), attribute.String("result", result), attribute.String("code", code))
		return n
	}
	expect := func(operation, result, code string, request func() *httptest.ResponseRecorder) {
		t.Helper()
		before := counted(operation, result, code)
		request()
		require.Equal(t, before+1, counted(operation, result, code))
	}

	winner, loser := signedIn(t, pool), signedIn(t, pool)
	var holdID string
	expect("hold", "ok", "", func() *httptest.ResponseRecorder {
		res := winner.createHold(eventID, "key-of-winner", seatsBody(seats...))
		holdID = decode[struct{ ID string }](t, res).ID
		return res
	})
	// Someone else was faster. That is a normal day, not an error.
	expect("hold", "refused", "seats_unavailable", func() *httptest.ResponseRecorder {
		return loser.createHold(eventID, "key-of-loser", seatsBody(seats...))
	})
	// Nothing answers at the address of Stripe in these tests.
	expect("checkout", "error", "payment_provider_error", func() *httptest.ResponseRecorder {
		return winner.do("POST", "/api/holds/"+holdID+"/checkout", "", "Idempotency-Key: checkout-key")
	})
	expect("release", "ok", "", func() *httptest.ResponseRecorder { return winner.do("DELETE", "/api/holds/"+holdID, "") })
}

func TestARequestIsOneTraceWithItsSQL(t *testing.T) {
	testotel.Start()
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	require.Equal(t, http.StatusCreated, signedIn(t, pool).createHold(eventID, "key-of-trace", seatsBody(seats...)).Code)

	requests := testotel.Spans(attribute.String("seatgate.event_id", eventID.String()))
	require.Len(t, requests, 1)
	request := requests[0]
	require.Equal(t, "POST /api/events/{event_id}/holds", request.Name())
	require.False(t, request.Parent().IsValid())

	var names []string
	for _, span := range testotel.Spans() {
		if span.SpanContext().TraceID() == request.SpanContext().TraceID() {
			names = append(names, span.Name())
		}
	}
	require.Subset(t, names, []string{"LockSeats", "InsertHold", "InsertSeatClaims"})
}

func TestRequestTimesHaveNoLabelsThatVisitorsCanInvent(t *testing.T) {
	testotel.Start()
	api := newAPI(event.NewService(testdb.Pool(t)))
	count := func(method, route string, status int) float64 {
		n, _ := testotel.Value(t, "http.server.request.duration", attribute.String("http.request.method", method),
			attribute.String("http.route", route), attribute.Int("http.response.status_code", status))
		return n
	}

	before := count("_OTHER", "unmatched", 405)
	api.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("BREW", "/nothing/"+uuid.New().String(), nil))
	require.Equal(t, before+1, count("_OTHER", "unmatched", 405))

	before = count("GET", "/api/events/{event_id}", 404)
	get(t, api, "/api/events/"+uuid.New().String())
	require.Equal(t, before+1, count("GET", "/api/events/{event_id}", 404))
}

func TestATraceIDFromOutsideIsIgnored(t *testing.T) {
	testotel.Start()
	id := uuid.New()
	req := httptest.NewRequest("GET", "/api/events/"+id.String(), nil)
	req.Header.Set("Traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	newAPI(event.NewService(testdb.Pool(t))).ServeHTTP(httptest.NewRecorder(), req)
	spans := testotel.Spans(attribute.String("seatgate.event_id", id.String()))
	require.Len(t, spans, 1)
	require.NotEqual(t, "0af7651916cd43dd8448eb211c80319c", spans[0].SpanContext().TraceID().String())
}
