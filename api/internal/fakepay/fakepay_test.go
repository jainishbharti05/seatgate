package fakepay_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
)

const secret = "whsec_fakepay_test"

// These tests use the real Stripe client, because that is what fakepay has to
// convince.

func newFake(t *testing.T, cfg fakepay.Config) (*fakepay.Server, *stripe.Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var received []string
	receiver := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		event, verifyErr := webhook.ConstructEvent(body, r.Header.Get("Stripe-Signature"), secret)
		mu.Lock()
		defer mu.Unlock()
		if err != nil || verifyErr != nil {
			received = append(received, "bad webhook")
			return
		}
		received = append(received, string(event.Type)+" "+event.ID)
	}))
	t.Cleanup(receiver.Close)
	cfg.WebhookURL, cfg.WebhookSecret = receiver.URL, secret
	fake := fakepay.New(cfg)
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	client := stripe.NewClient("sk_test_fake", stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
		URL: stripe.String(server.URL), MaxNetworkRetries: stripe.Int64(0),
		LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull},
	})))
	return fake, client, func() []string {
		fake.Wait()
		mu.Lock()
		defer mu.Unlock()
		return received
	}
}

func create(t *testing.T, client *stripe.Client, key string, amount int64) (*stripe.PaymentIntent, error) {
	t.Helper()
	params := &stripe.PaymentIntentCreateParams{
		Amount: stripe.Int64(amount), Currency: stripe.String("usd"), CaptureMethod: stripe.String("manual"),
	}
	params.SetIdempotencyKey(key)
	return client.V1PaymentIntents.Create(t.Context(), params)
}

func TestAPaymentFromCreateToRefund(t *testing.T) {
	_, client, webhooks := newFake(t, fakepay.Config{})
	pi, err := create(t, client, "k1", 5000)
	require.NoError(t, err)
	require.Equal(t, stripe.PaymentIntentStatusRequiresPaymentMethod, pi.Status)
	require.NotEmpty(t, pi.ClientSecret)

	_, err = client.V1PaymentIntents.Capture(t.Context(), pi.ID, nil)
	requireCode(t, err, http.StatusBadRequest, stripe.ErrorCodePaymentIntentUnexpectedState)

	pi, err = client.V1PaymentIntents.Confirm(t.Context(), pi.ID, &stripe.PaymentIntentConfirmParams{PaymentMethod: stripe.String("pm_card_visa")})
	require.NoError(t, err)
	require.Equal(t, stripe.PaymentIntentStatusRequiresCapture, pi.Status)
	require.EqualValues(t, 5000, pi.AmountCapturable)

	pi, err = client.V1PaymentIntents.Capture(t.Context(), pi.ID, nil)
	require.NoError(t, err)
	require.Equal(t, stripe.PaymentIntentStatusSucceeded, pi.Status)
	require.EqualValues(t, 5000, pi.AmountReceived)

	_, err = client.V1PaymentIntents.Cancel(t.Context(), pi.ID, nil)
	requireCode(t, err, http.StatusBadRequest, stripe.ErrorCodePaymentIntentUnexpectedState)

	refund := &stripe.RefundCreateParams{PaymentIntent: stripe.String(pi.ID)}
	_, err = client.V1Refunds.Create(t.Context(), refund)
	require.NoError(t, err)
	_, err = client.V1Refunds.Create(t.Context(), refund)
	requireCode(t, err, http.StatusBadRequest, stripe.ErrorCodeChargeAlreadyRefunded)

	require.Len(t, webhooks(), 2)
}

func TestADeclinedCardCanBeReplaced(t *testing.T) {
	_, client, webhooks := newFake(t, fakepay.Config{})
	pi, err := create(t, client, "k1", 5000)
	require.NoError(t, err)

	confirm := &stripe.PaymentIntentConfirmParams{PaymentMethod: stripe.String("pm_card_visa_chargeDeclined")}
	_, err = client.V1PaymentIntents.Confirm(t.Context(), pi.ID, confirm)
	requireCode(t, err, http.StatusPaymentRequired, stripe.ErrorCodeCardDeclined)
	require.Len(t, webhooks(), 1)
	require.Contains(t, webhooks()[0], "payment_intent.payment_failed")

	confirm = &stripe.PaymentIntentConfirmParams{PaymentMethod: stripe.String("pm_card_visa")}
	pi, err = client.V1PaymentIntents.Confirm(t.Context(), pi.ID, confirm)
	require.NoError(t, err)
	require.Equal(t, stripe.PaymentIntentStatusRequiresCapture, pi.Status)
}

func TestAnAuthorizationCanBeCanceled(t *testing.T) {
	fake, client, _ := newFake(t, fakepay.Config{})
	pi, err := create(t, client, "k1", 5000)
	require.NoError(t, err)
	require.NoError(t, fake.Pay(pi.ID))
	pi, err = client.V1PaymentIntents.Cancel(t.Context(), pi.ID, nil)
	require.NoError(t, err)
	require.Equal(t, stripe.PaymentIntentStatusCanceled, pi.Status)
	require.Zero(t, pi.AmountCapturable)
	require.Error(t, fake.Pay(pi.ID))
}

func TestAKeyKeepsItsFirstAnswerEvenAnError(t *testing.T) {
	fake, client, _ := newFake(t, fakepay.Config{})
	first, err := create(t, client, "k1", 5000)
	require.NoError(t, err)
	again, err := create(t, client, "k1", 5000)
	require.NoError(t, err)
	require.Equal(t, first.ID, again.ID)
	_, err = create(t, client, "k1", 6000)
	var stripeErr *stripe.Error
	require.ErrorAs(t, err, &stripeErr)
	require.Equal(t, stripe.ErrorTypeIdempotency, stripeErr.Type)

	fake.Break("create", fakepay.ErrorBefore)
	_, err = create(t, client, "k2", 5000)
	requireCode(t, err, http.StatusInternalServerError, "")
	fake.Fix("create")
	_, err = create(t, client, "k2", 5000)
	requireCode(t, err, http.StatusInternalServerError, "") // replayed
	_, err = create(t, client, "k3", 5000)
	require.NoError(t, err)
}

func TestALostAnswerStillDidTheWork(t *testing.T) {
	fake, client, _ := newFake(t, fakepay.Config{})
	pi, err := create(t, client, "k1", 5000)
	require.NoError(t, err)
	require.NoError(t, fake.Pay(pi.ID))
	fake.Break("capture", fakepay.LostAnswer)
	_, err = client.V1PaymentIntents.Capture(t.Context(), pi.ID, nil)
	require.Error(t, err)
	require.Equal(t, "succeeded", fake.Intent(pi.ID).Status)
}

func TestWebhooksCanBeDuplicatedOrDropped(t *testing.T) {
	for name, c := range map[string]struct {
		cfg  fakepay.Config
		want int
	}{
		"duplicated": {fakepay.Config{DuplicateRate: 1}, 2},
		"dropped":    {fakepay.Config{DropRate: 1}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			fake, client, webhooks := newFake(t, c.cfg)
			pi, err := create(t, client, "k1", 5000)
			require.NoError(t, err)
			require.NoError(t, fake.Pay(pi.ID))
			got := webhooks()
			require.Len(t, got, c.want)
			for _, event := range got {
				require.Equal(t, got[0], event) // the same event id
			}
		})
	}
}

// A shopper confirms with the client secret and never sees the secret key.
func TestConfirmNeedsTheClientSecretOrTheKey(t *testing.T) {
	fake, client, _ := newFake(t, fakepay.Config{})
	pi, err := create(t, client, "k1", 5000)
	require.NoError(t, err)
	confirm := func(clientSecret string) int {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/payment_intents/"+pi.ID+"/confirm?payment_method=pm_card_visa&client_secret="+clientSecret, nil)
		res := httptest.NewRecorder()
		fake.ServeHTTP(res, req)
		require.Equal(t, "*", res.Header().Get("Access-Control-Allow-Origin"), "a browser would hide the answer")
		return res.Code
	}
	require.Equal(t, http.StatusUnauthorized, confirm("wrong"))
	require.Equal(t, http.StatusOK, confirm(pi.ClientSecret))
}

func requireCode(t *testing.T, err error, status int, code stripe.ErrorCode) {
	t.Helper()
	var stripeErr *stripe.Error
	require.ErrorAs(t, err, &stripeErr)
	require.Equal(t, status, stripeErr.HTTPStatusCode)
	require.Equal(t, code, stripeErr.Code)
}

func TestListingGoesThroughAllPagesNewestFirst(t *testing.T) {
	fake, client, _ := newFake(t, fakepay.Config{})
	var want []string
	for i := range 5 {
		pi, err := create(t, client, "key-"+string(rune('a'+i)), 5000)
		require.NoError(t, err)
		want = append([]string{pi.ID}, want...)
	}
	// One is too old to be listed, and one was paid and refunded.
	fake.Change(want[4], func(pi *fakepay.Intent) { pi.Created -= 3600 })
	fake.Change(want[1], func(pi *fakepay.Intent) {
		pi.Status, pi.AmountReceived, pi.AmountRefunded = "succeeded", pi.Amount, pi.Amount
	})

	params := &stripe.PaymentIntentListParams{CreatedRange: &stripe.RangeQueryParams{GreaterThanOrEqual: time.Now().Unix() - 600}}
	params.Limit = stripe.Int64(2) // so that it takes several pages
	params.AddExpand("data.latest_charge")
	var got, refunded []string
	for pi, err := range client.V1PaymentIntents.List(t.Context(), params).All(t.Context()) {
		require.NoError(t, err)
		got = append(got, pi.ID)
		if pi.LatestCharge != nil && pi.LatestCharge.Refunded {
			refunded = append(refunded, pi.ID)
		}
	}
	require.Equal(t, want[:4], got)
	require.Equal(t, want[1:2], refunded)
}
