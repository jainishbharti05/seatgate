package payment

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// The other tests are worth as much as fakepay resembles Stripe. This one runs
// the same calls against both. `make test-stripe` adds the real sandbox, which
// needs the key from .env.
func TestFakepayAndStripeBehaveTheSame(t *testing.T) {
	t.Run("fakepay", func(t *testing.T) {
		server := httptest.NewServer(fakepay.New(fakepay.Config{}))
		defer server.Close()
		testStripe(t, NewStripe("sk_test_fake", server.URL))
	})
	t.Run("stripe", func(t *testing.T) {
		if os.Getenv("SEATGATE_USE_STRIPE") == "" {
			t.Skip("runs only with make test-stripe")
		}
		key := os.Getenv("STRIPE_SECRET_KEY")
		require.Regexp(t, `^[sr]k_test_`, key, "STRIPE_SECRET_KEY must be a sandbox key")
		testStripe(t, NewStripe(key, ""))
	})
}

const amount = 5000

func testStripe(t *testing.T, s *Stripe) {
	start := time.Now()
	newPayment := func() store.Payment {
		return store.Payment{ID: uuid.New(), AmountCents: amount, Currency: currency}
	}
	created := func(t *testing.T) (store.Payment, intent) {
		t.Helper()
		p := newPayment()
		pi, err := s.create(t.Context(), p)
		require.NoError(t, err)
		p.ProviderRef = &pi.ID
		return p, pi
	}
	// confirm does what the card form in the browser does.
	confirm := func(t *testing.T, p store.Payment, card string) (intent, error) {
		t.Helper()
		return result(s.client.V1PaymentIntents.Confirm(t.Context(), *p.ProviderRef, &stripe.PaymentIntentConfirmParams{
			PaymentMethod: &card, ReturnURL: new("http://localhost:8080"),
		}))
	}
	authorized := func(t *testing.T) store.Payment {
		t.Helper()
		p, _ := created(t)
		pi, err := confirm(t, p, "pm_card_visa")
		require.NoError(t, err)
		require.Equal(t, intentAuthorized, pi.Status)
		require.EqualValues(t, amount, pi.AmountCapturable)
		require.Zero(t, pi.AmountReceived)
		return p
	}
	requireRefused := func(t *testing.T, err error, status int, code stripe.ErrorCode) {
		t.Helper()
		var refused *stripeError
		require.ErrorAs(t, err, &refused)
		require.Equal(t, status, refused.status)
		require.Equal(t, code, refused.code)
		require.NotContains(t, err.Error(), "_secret_")
	}

	t.Run("create, once per key", func(t *testing.T) {
		p, pi := created(t)
		require.Equal(t, intentNeedsCard, pi.Status)
		require.Equal(t, "usd", pi.Currency)
		require.Zero(t, pi.AmountCapturable)
		require.Contains(t, pi.clientSecret, pi.ID+"_secret_")
		again, err := s.create(t.Context(), p)
		require.NoError(t, err)
		require.Equal(t, pi.ID, again.ID)

		p.AmountCents++
		_, err = s.create(t.Context(), p)
		var refused *stripeError
		require.ErrorAs(t, err, &refused)
		require.Equal(t, stripe.ErrorTypeIdempotency, refused.errorType)
		require.Equal(t, http.StatusBadRequest, refused.status)
	})

	t.Run("declined, and then a good card", func(t *testing.T) {
		p, _ := created(t)
		_, err := confirm(t, p, "pm_card_visa_chargeDeclined")
		requireRefused(t, err, http.StatusPaymentRequired, stripe.ErrorCodeCardDeclined)
		pi, err := s.get(t.Context(), *p.ProviderRef)
		require.NoError(t, err)
		require.Equal(t, intentNeedsCard, pi.Status)
		pi, err = confirm(t, p, "pm_card_visa")
		require.NoError(t, err)
		require.Equal(t, intentAuthorized, pi.Status)
	})

	t.Run("the bank wants to check the shopper", func(t *testing.T) {
		p, _ := created(t)
		pi, err := confirm(t, p, "pm_card_authenticationRequired")
		require.NoError(t, err)
		require.Equal(t, intentNeedsAction, pi.Status)
		require.Zero(t, pi.AmountCapturable)
		pi, err = s.cancel(t.Context(), p)
		require.NoError(t, err)
		require.Equal(t, intentCanceled, pi.Status)
	})

	t.Run("capture, once", func(t *testing.T) {
		p := authorized(t)
		pi, err := s.capture(t.Context(), p)
		require.NoError(t, err)
		require.Equal(t, intentPaid, pi.Status)
		require.EqualValues(t, amount, pi.AmountReceived)
		require.Zero(t, pi.AmountCapturable)

		p.KeyVersion++ // a new key, so this is not a repeated answer
		_, err = s.capture(t.Context(), p)
		requireRefused(t, err, http.StatusBadRequest, stripe.ErrorCodePaymentIntentUnexpectedState)
		_, err = s.cancel(t.Context(), p)
		requireRefused(t, err, http.StatusBadRequest, stripe.ErrorCodePaymentIntentUnexpectedState)
	})

	t.Run("cancel an authorization, once", func(t *testing.T) {
		p := authorized(t)
		pi, err := s.cancel(t.Context(), p)
		require.NoError(t, err)
		require.Equal(t, intentCanceled, pi.Status)
		require.Zero(t, pi.AmountCapturable)
		require.Zero(t, pi.AmountReceived)

		p.KeyVersion++
		_, err = s.cancel(t.Context(), p)
		requireRefused(t, err, http.StatusBadRequest, stripe.ErrorCodePaymentIntentUnexpectedState)
		_, err = s.capture(t.Context(), p)
		requireRefused(t, err, http.StatusBadRequest, stripe.ErrorCodePaymentIntentUnexpectedState)
		_, err = confirm(t, p, "pm_card_visa")
		requireRefused(t, err, http.StatusBadRequest, stripe.ErrorCodePaymentIntentUnexpectedState)
	})

	t.Run("list and refund", func(t *testing.T) {
		p := authorized(t)
		listed := func() bool {
			paid, err := s.paidSince(t.Context(), start.Add(-time.Minute))
			require.NoError(t, err)
			return slices.Contains(paid, paidIntent{ID: *p.ProviderRef, PaymentID: p.ID.String()})
		}
		require.False(t, listed(), "not paid yet")
		_, err := s.capture(t.Context(), p)
		require.NoError(t, err)
		require.True(t, listed())

		require.NoError(t, s.refund(t.Context(), *p.ProviderRef, "refund-"+p.ID.String()))
		require.False(t, listed(), "refunded")
		// Under another key Stripe says that it was refunded before.
		require.NoError(t, s.refund(t.Context(), *p.ProviderRef, "again-"+p.ID.String()))
	})

	t.Run("an unknown PaymentIntent", func(t *testing.T) {
		_, err := s.get(t.Context(), "pi_doesnotexist")
		requireRefused(t, err, http.StatusNotFound, stripe.ErrorCodeResourceMissing)
	})
}
