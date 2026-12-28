package httpapi_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

var codes = ticket.NewCodes([]byte("a ticket key that only this test file uses"))

// A purchase from the first click to the confirmed booking. Only the card form
// is missing, so the test pays at fakepay itself.
func TestPurchase(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, seats := newEvent(t, pool)
	const secret = "whsec_http_test"
	var logs bytes.Buffer

	// fakepay sends webhooks to the api, and the api calls fakepay.
	var api http.Handler
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { api.ServeHTTP(w, r) }))
	defer apiServer.Close()
	fake := fakepay.New(fakepay.Config{WebhookURL: apiServer.URL + "/webhooks/stripe", WebhookSecret: secret})
	stripeServer := httptest.NewServer(fake)
	defer stripeServer.Close()

	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	payments := payment.NewService(pool, payment.NewStripe("sk_test_fake", stripeServer.URL), logger)
	api = httpapi.New(httpapi.Deps{
		Logger: logger, Holds: hold.NewService(pool), Payments: payments, Bookings: booking.NewService(pool, codes), Cancellations: booking.NewService(pool, codes), Webhooks: payment.NewInbox(pool, secret),
		Auth: auth.NewService(pool, []byte("a key that only this test file uses")), SkipSignInCode: true, Admissions: tokens,
	})
	newShopper := func() *client {
		c := &client{t: t, api: api, cookies: map[string]string{}}
		require.Equal(t, http.StatusOK, c.do("POST", "/api/session", `{"email":"`+uuid.New().String()+`@example.com"}`).Code)
		return c
	}
	shopper, other := newShopper(), newShopper()

	h := decode[hold.Hold](t, shopper.createHold(eventID, "hold-key", seatsBody(seats...)))
	path := "/api/holds/" + h.ID.String()
	requireError(t, shopper.do("POST", path+"/checkout", ""), http.StatusBadRequest, "invalid_request") // no key
	requireError(t, other.do("POST", path+"/checkout", "", "Idempotency-Key: checkout-key"), http.StatusNotFound, "not_found")
	requireError(t, shopper.do("POST", path+"/checkout", "", "Idempotency-Key: hold-key"), http.StatusUnprocessableEntity, "idempotency_key_reused")

	fake.Break("create", fakepay.ErrorBefore)
	requireError(t, shopper.do("POST", path+"/checkout", "", "Idempotency-Key: checkout-key"), http.StatusBadGateway, "payment_provider_error")
	fake.Fix("create")

	res := shopper.do("POST", path+"/checkout", "", "Idempotency-Key: checkout-key")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "true", res.Header().Get("Idempotency-Replayed"))
	c := decode[struct {
		ClientSecret string `json:"client_secret"`
		AmountCents  int64  `json:"amount_cents"`
	}](t, res)
	require.EqualValues(t, 10000, c.AmountCents)
	require.Equal(t, "paying", decode[hold.Hold](t, shopper.do("GET", path, "")).Status)

	id, _, _ := strings.Cut(c.ClientSecret, "_secret_")
	require.NoError(t, fake.Pay(id))
	fake.Wait() // the webhook has been answered
	require.NoError(t, payments.ProcessWebhooks(t.Context()))
	got := decode[hold.Hold](t, shopper.do("GET", path, ""))
	require.Equal(t, "booked", got.Status)
	require.Equal(t, "pending_capture", got.Booking.Status)
	early := decode[booking.Booking](t, shopper.do("GET", "/api/bookings/"+got.Booking.ID.String(), ""))
	require.Len(t, early.Seats, 2)
	require.Nil(t, early.Seats[0].Ticket, "there are no tickets before the money is taken")
	require.NoError(t, payments.Work(t.Context()))
	require.Equal(t, "confirmed", decode[hold.Hold](t, shopper.do("GET", path, "")).Booking.Status)

	bookingPath := "/api/bookings/" + got.Booking.ID.String()
	res = shopper.do("GET", bookingPath, "")
	require.Equal(t, http.StatusOK, res.Code)
	bought := decode[booking.Booking](t, res)
	require.Equal(t, "confirmed", bought.Status)
	require.EqualValues(t, 10000, bought.TotalCents)
	require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
	require.Equal(t, eventID, bought.Event.ID)
	require.Equal(t, "Hall", bought.Event.Venue)
	require.Len(t, bought.Seats, 2)
	for i, s := range bought.Seats {
		require.NotNil(t, s.Ticket)
		ticketID, err := codes.Parse(s.Ticket.Code)
		require.NoError(t, err)
		require.Equal(t, seats[i], testdb.QueryOne[int64](t, pool, `SELECT seat_id FROM tickets WHERE id = $1 AND booking_id = $2`, ticketID, bought.ID))
		require.Len(t, s.Ticket.QR, 21)
		require.NotContains(t, logs.String(), s.Ticket.Code)
		s.Ticket = nil
		require.Equal(t, booking.Seat{ID: seats[i], Section: "Floor", Row: "A", Number: int32(i + 1)}, s)
	}

	// The list has the same booking without its tickets, and nobody else's.
	res = shopper.do("GET", "/api/bookings", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.NotContains(t, res.Body.String(), "ticket")
	type list struct{ Bookings []booking.Booking }
	mine := decode[list](t, res).Bookings
	require.Len(t, mine, 1)
	require.Equal(t, bought.ID, mine[0].ID)
	require.Len(t, mine[0].Seats, 2)
	require.JSONEq(t, `{"bookings":[]}`, other.do("GET", "/api/bookings", "").Body.String())
	stranger := &client{t: t, api: api, cookies: map[string]string{}}
	requireError(t, stranger.do("GET", "/api/bookings", ""), http.StatusUnauthorized, "unauthenticated")
	requireError(t, stranger.do("GET", bookingPath, ""), http.StatusUnauthorized, "unauthenticated")
	requireError(t, other.do("GET", bookingPath, ""), http.StatusNotFound, "not_found")
	requireError(t, shopper.do("GET", "/api/bookings/not-a-uuid", ""), http.StatusNotFound, "not_found")

	requireError(t, shopper.do("POST", path+"/checkout", "", "Idempotency-Key: checkout-key"), http.StatusConflict, "already_booked")
	requireError(t, shopper.do("DELETE", path, ""), http.StatusConflict, "already_booked")
	require.NotContains(t, logs.String(), c.ClientSecret)

	cancel := bookingPath + "/cancel"
	requireError(t, stranger.do("POST", cancel, ""), http.StatusUnauthorized, "unauthenticated")
	requireError(t, other.do("POST", cancel, ""), http.StatusNotFound, "not_found")
	requireError(t, shopper.do("POST", "/api/bookings/not-a-uuid/cancel", ""), http.StatusNotFound, "not_found")
	res = shopper.do("POST", cancel, "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
	canceled := decode[booking.Booking](t, res)
	require.Equal(t, "canceled", canceled.Status)
	require.Equal(t, "pending", canceled.Refund)
	require.NoError(t, payments.Work(t.Context()))
	require.Equal(t, "done", decode[booking.Booking](t, shopper.do("GET", bookingPath, "")).Refund)
	require.Equal(t, "done", decode[list](t, shopper.do("GET", "/api/bookings", "")).Bookings[0].Refund)
	require.EqualValues(t, 10000, fake.Intent(id).AmountRefunded)
}

func TestCancelRefusalsHaveTheirOwnAnswers(t *testing.T) {
	pool := testdb.OwnPool(t)
	c := signedIn(t, pool)
	user := testdb.QueryOne[uuid.UUID](t, pool, `SELECT id FROM users`)
	for change, code := range map[string]string{
		`UPDATE events SET starts_at = now() + interval '23 hours'`:                 "too_late_to_cancel",
		`UPDATE tickets SET used_at = now(), scan_id = gen_random_uuid()`:           "ticket_used",
		`UPDATE bookings SET status = 'pending_capture' WHERE status = 'confirmed'`: "not_paid",
	} {
		eventID, seats := newEvent(t, pool)
		testdb.SellSeats(t, pool, eventID, user, seats)
		testdb.Exec(t, pool, change)
		id := testdb.QueryOne[uuid.UUID](t, pool, `SELECT id FROM bookings WHERE event_id = $1`, eventID)
		requireError(t, c.do("POST", "/api/bookings/"+id.String()+"/cancel", ""), http.StatusConflict, code)
	}
}

func TestCheckoutOfAnEndedHoldIsGone(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	c := signedIn(t, pool)
	h := decode[hold.Hold](t, c.createHold(eventID, "hold-key", seatsBody(seats...)))
	path := "/api/holds/" + h.ID.String()
	require.Equal(t, http.StatusNoContent, c.do("DELETE", path, "").Code)
	requireError(t, c.do("POST", path+"/checkout", "", "Idempotency-Key: checkout-key"), http.StatusGone, "hold_ended")
}

func TestUnsignedWebhookIsRefusedAndLogged(t *testing.T) {
	var logs bytes.Buffer
	api := httpapi.New(httpapi.Deps{
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Webhooks: payment.NewInbox(testdb.Pool(t), "whsec_x"),
	})
	c := &client{t: t, api: api}
	requireError(t, c.do("POST", "/webhooks/stripe", "{}"), http.StatusBadRequest, "invalid_request")
	require.Contains(t, logs.String(), "webhook refused")
	requireError(t, c.do("POST", "/webhooks/stripe", strings.Repeat("x", 70_000)), http.StatusBadRequest, "invalid_request")
}
