package payment_test

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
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
	user, h := s.hold()
	s.fake.Break("create", fakepay.ErrorAfter)
	_, _, err := s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
	require.Error(t, err)
	s.fake.Fix("create")
	_, _, err = s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
	require.NoError(t, err)
	ref := s.ref(h)
	var spare string
	for _, pi := range s.fake.Intents() {
		if pi.ID != ref {
			spare = pi.ID
		}
	}
	require.NotEmpty(t, spare)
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

func TestTheAuditSaysWhenItCouldNotAskStripe(t *testing.T) {
	s := newShop(t)
	s.fake.Break("list", fakepay.ErrorBefore)
	_, err := s.payments.Audit(t.Context())
	require.Error(t, err)
}
