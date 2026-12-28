package payment_test

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/testotel"
)

func (s *shop) audit(wantProblems int) {
	s.t.Helper()
	problems, err := s.payments.Audit(s.t.Context())
	require.NoError(s.t, err)
	require.Equal(s.t, wantProblems, problems, "problems found")
}

// takeMoney is what no code of ours does.
func (s *shop) takeMoney(ref string) {
	s.t.Helper()
	s.fake.Change(ref, func(pi *fakepay.Intent) {
		pi.Status, pi.AmountReceived, pi.AmountCapturable = "succeeded", pi.Amount, 0
	})
}

// checkoutWithSpare ends with two PaymentIntents for one payment, because the
// answer to the first one was an error.
func (s *shop) checkoutWithSpare() (h hold.Hold, spare string) {
	s.t.Helper()
	user, h := s.hold()
	s.fake.Break("create", fakepay.ErrorAfter)
	_, _, err := s.payments.Checkout(s.t.Context(), "checkout-key", user, h.ID)
	require.Error(s.t, err)
	s.fake.Fix("create")
	_, _, err = s.payments.Checkout(s.t.Context(), "checkout-key", user, h.ID)
	require.NoError(s.t, err)
	ref := s.ref(h)
	for _, pi := range s.fake.Intents() {
		if pi.ID != ref && pi.Metadata["payment_id"] == s.fake.Intent(ref).Metadata["payment_id"] {
			spare = pi.ID
		}
	}
	require.NotEmpty(s.t, spare)
	return h, spare
}

func TestTheAuditLeavesGoodPaymentsAlone(t *testing.T) {
	s := newShop(t)
	_, h, ref := s.checkout()
	s.audit(0) // nobody has paid yet
	require.NoError(t, s.fake.Pay(ref))
	s.audit(0) // authorized, not booked yet
	s.deliver(authorized)
	require.NoError(t, s.payments.ProcessWebhooks(t.Context()))
	s.takeMoney(ref) // captured, but the worker died before it could record it
	s.audit(0)
	s.fake.Change(ref, func(pi *fakepay.Intent) { pi.Status, pi.AmountCapturable = "requires_capture", pi.Amount })
	s.later()
	s.work()
	s.audit(0)
	s.work()
	s.requireSold(h)
}

func TestTheAuditRefundsMoneyTakenWithoutABooking(t *testing.T) {
	for name, end := range map[string]func(*shop, uuid.UUID, hold.Hold, string){
		"after the payment was canceled": func(s *shop, user uuid.UUID, h hold.Hold, _ string) {
			require.NoError(s.t, s.holds.Release(s.t.Context(), user, h.ID))
			s.work()
			require.Equal(s.t, "canceled", s.state(h)[2])
		},
		"after the capture failed": func(s *shop, _ uuid.UUID, h hold.Hold, ref string) {
			require.NoError(s.t, s.fake.Pay(ref))
			s.deliver(authorized)
			require.NoError(s.t, s.payments.ProcessWebhooks(s.t.Context()))
			s.fake.Change(ref, func(pi *fakepay.Intent) { pi.Status, pi.AmountCapturable = "canceled", 0 })
			s.work()
			require.Equal(s.t, "failed", s.state(h)[2])
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			user, h, ref := s.checkout()
			end(s, user, h, ref)
			s.takeMoney(ref)
			s.audit(1)
			s.work()
			require.Equal(t, "refunded", s.state(h)[2])
			require.Positive(t, s.fake.Intent(ref).AmountRefunded)
			require.Contains(t, s.logs.String(), `"level":"ERROR"`)
			s.audit(0)
		})
	}
}

// An error from Stripe can lead to two PaymentIntents for one payment. Only
// one is stored, and the other must not cost anyone money.
func TestTheAuditRefundsASecondPaymentIntent(t *testing.T) {
	s := newShop(t)
	h, spare := s.checkoutWithSpare()
	ref := s.ref(h)
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	s.work()

	s.takeMoney(spare)
	s.audit(1)
	require.Positive(t, s.fake.Intent(spare).AmountRefunded)
	require.Zero(t, s.fake.Intent(ref).AmountRefunded)
	require.Equal(t, bookedAndPaid, s.state(h))
	s.audit(0)
}

// Two databases can share one Stripe sandbox, or the local one was deleted. The
// audit must not refund what it doesn't know.
func TestTheAuditOnlyReportsPaymentsOfOthers(t *testing.T) {
	s := newShop(t)
	_, h, ref := s.checkout()
	s.takeMoney(ref)
	testdb.Exec(t, s.pool, `DELETE FROM payments WHERE hold_id = $1`, h.ID)
	s.audit(0)
	require.Zero(t, s.fake.Intent(ref).AmountRefunded)
	require.Contains(t, s.logs.String(), ref)
	require.Contains(t, s.logs.String(), `"level":"WARN"`)
}

func TestTheAuditReportsDamagedData(t *testing.T) {
	s := newShop(t)
	_, h := s.hold()
	testdb.Exec(t, s.pool, `UPDATE seat_claims SET live = false WHERE hold_id = $1`, h.ID)
	s.audit(2) // two seats
	require.Contains(t, s.logs.String(), `"level":"ERROR"`)
}

// While Stripe is down, a seat that was sold twice must still raise the alert, and
// an audit that could not look everywhere must not end one.
func TestTheAuditReportsWhatItFoundWhenStripeIsDown(t *testing.T) {
	testotel.Start()
	s := newShop(t)
	_, h := s.hold()
	s.fake.Break("list", fakepay.ErrorBefore)
	testdb.Exec(t, s.pool, `UPDATE seat_claims SET live = false WHERE hold_id = $1`, h.ID)
	problems, err := s.payments.Audit(t.Context())
	require.Error(t, err)
	require.Equal(t, 2, problems)
	violations := func() float64 {
		n, _ := testotel.Value(t, "seatgate.audit.violations")
		return n
	}
	require.EqualValues(t, 2, violations())

	testdb.Exec(t, s.pool, `UPDATE seat_claims SET live = true WHERE hold_id = $1`, h.ID)
	_, err = s.payments.Audit(t.Context())
	require.Error(t, err)
	require.EqualValues(t, 2, violations())
	s.fake.Fix("list")
	s.audit(0)
	require.Zero(t, violations())
}

func TestOneFailedRefundDoesNotStopTheAudit(t *testing.T) {
	s := newShop(t)
	// The worker refunds this one later, so the audit doesn't need Stripe for it.
	user, h, ref := s.checkout()
	require.NoError(t, s.holds.Release(t.Context(), user, h.ID))
	s.work()
	s.takeMoney(ref)
	// Newer, so the audit comes to it first. Its refund fails.
	_, spare := s.checkoutWithSpare()
	s.takeMoney(spare)
	s.fake.Break("refund", fakepay.ErrorBefore)

	problems, err := s.payments.Audit(t.Context())
	require.ErrorContains(t, err, spare)
	require.Equal(t, 1, problems)
	s.fake.Fix("refund")
	s.work()
	require.Equal(t, "refunded", s.state(h)[2])
}
