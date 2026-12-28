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
)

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
		Logger: logger, Holds: hold.NewService(pool), Payments: payments, Bookings: booking.NewService(pool), Webhooks: payment.NewInbox(pool, secret),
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
	require.NoError(t, payments.Work(t.Context()))
	require.Equal(t, "confirmed", decode[hold.Hold](t, shopper.do("GET", path, "")).Booking.Status)

	bookingPath := "/api/bookings/" + got.Booking.ID.String()
	res = shopper.do("GET", bookingPath, "")
	require.Equal(t, http.StatusOK, res.Code)
	bought := decode[booking.Booking](t, res)
	require.Equal(t, "confirmed", bought.Status)
	require.EqualValues(t, 10000, bought.TotalCents)
	require.Equal(t, []booking.Seat{
		{ID: seats[0], Section: "Floor", Row: "A", Number: 1},
		{ID: seats[1], Section: "Floor", Row: "A", Number: 2},
	}, bought.Seats)
	requireError(t, other.do("GET", bookingPath, ""), http.StatusNotFound, "not_found")
	requireError(t, shopper.do("GET", "/api/bookings/not-a-uuid", ""), http.StatusNotFound, "not_found")

	requireError(t, shopper.do("POST", path+"/checkout", "", "Idempotency-Key: checkout-key"), http.StatusConflict, "already_booked")
	requireError(t, shopper.do("DELETE", path, ""), http.StatusConflict, "already_booked")
	require.NotContains(t, logs.String(), c.ClientSecret)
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
