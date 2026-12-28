package payment_test

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

var canceledAndRefunded = [3]string{"released", "canceled", "refunded"}

// buy returns a paid booking and the way to cancel it.
func (s *shop) buy() (h hold.Hold, ref string, cancel func() (booking.Booking, error)) {
	s.t.Helper()
	user, h, ref := s.checkout()
	require.NoError(s.t, s.fake.Pay(ref))
	s.deliver(authorized)
	s.work()
	s.requireSold(h)
	id := testdb.QueryOne[uuid.UUID](s.t, s.pool, `SELECT id FROM bookings WHERE hold_id = $1`, h.ID)
	bookings := booking.NewService(s.pool, ticket.NewCodes([]byte("a key that only this test uses")))
	return h, ref, func() (booking.Booking, error) { return bookings.Cancel(s.t.Context(), user, id) }
}

func (s *shop) requireRefundedOnce(h hold.Hold, ref string) {
	s.t.Helper()
	require.Equal(s.t, canceledAndRefunded, s.state(h))
	require.Equal(s.t, h.TotalCents, s.fake.Intent(ref).AmountRefunded)
	s.audit(0)
}

func TestACanceledBookingIsRefundedOnce(t *testing.T) {
	s := newShop(t)
	h, ref, cancel := s.buy()
	var clicks errgroup.Group
	for range 20 {
		clicks.Go(func() error { _, err := cancel(); return err })
	}
	require.NoError(t, clicks.Wait())
	require.Equal(t, [3]string{"released", "canceled", "refund_pending"}, s.state(h))
	s.audit(0) // the money is still here, and that is fine
	var workers errgroup.Group
	for range 4 {
		workers.Go(func() error { return s.payments.Work(t.Context()) })
	}
	require.NoError(t, workers.Wait())
	s.requireRefundedOnce(h, ref)

	// Everything again, and late news about the payment.
	_, err := cancel()
	require.NoError(t, err)
	s.deliver(authorized)
	s.deliver(succeeded)
	s.later()
	s.work()
	s.requireRefundedOnce(h, ref)
	s.requireSeatsFree(h)
}

func TestARefundSurvivesAnErrorFromStripe(t *testing.T) {
	for name, fault := range map[string]fakepay.Fault{
		"nothing happened": fakepay.ErrorBefore, "it happened anyway": fakepay.ErrorAfter, "the answer got lost": fakepay.LostAnswer,
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			h, ref, cancel := s.buy()
			_, err := cancel()
			require.NoError(t, err)
			s.fake.Break("refund", fault)
			s.work()
			require.Equal(t, "refund_pending", s.state(h)[2])
			s.requireSeatsFree(h) // they don't wait for Stripe
			s.fake.Fix("refund")
			s.later()
			s.work()
			s.requireRefundedOnce(h, ref)
		})
	}
}

// Someone gave the money back by hand in the Stripe dashboard.
func TestAPaymentThatWasAlreadyRefundedIsNotRefundedAgain(t *testing.T) {
	s := newShop(t)
	h, ref, cancel := s.buy()
	s.fake.Change(ref, func(pi *fakepay.Intent) { pi.AmountRefunded = pi.AmountReceived })
	_, err := cancel()
	require.NoError(t, err)
	s.work()
	s.requireRefundedOnce(h, ref)
}
