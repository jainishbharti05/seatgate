package payment_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/testotel"
)

// expectCount checks that f raises a counter by n.
func expectCount(t *testing.T, n float64, name string, attr attribute.KeyValue, f func()) {
	t.Helper()
	before, _ := testotel.Value(t, name, attr)
	f()
	after, _ := testotel.Value(t, name, attr)
	require.Equal(t, before+n, after, "%s %s", name, attr.Value.AsString())
}

// The webhook, the capture and the calls to Stripe are separate traces, minutes
// apart. The payment id finds them all.
func TestEveryTraceOfAPurchaseNamesThePayment(t *testing.T) {
	testotel.Start()
	s := newShop(t)
	_, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	s.work()
	s.requireSold(h)

	paymentID := testdb.QueryOne[string](t, s.pool, `SELECT id::text FROM payments WHERE hold_id = $1`, h.ID)
	calls := map[string][]string{} // the names of the spans below each of them
	for _, root := range testotel.Spans(attribute.String("seatgate.payment_id", paymentID)) {
		calls[root.Name()] = []string{}
		for _, span := range testotel.Spans() {
			if span.Parent().SpanID() == root.SpanContext().SpanID() {
				calls[root.Name()] = append(calls[root.Name()], span.Name())
			}
		}
	}
	require.Contains(t, calls["process webhook"], "LockHoldForPayment")
	require.Contains(t, calls["payment capture_pending"], "POST")
	require.Contains(t, calls["payment capture_pending"], "MarkCaptured")
	require.Contains(t, calls, "start payment")
}

func TestBookingsAreCountedByWhatConfirmedThem(t *testing.T) {
	testotel.Start()
	s := newShop(t)
	_, _, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	expectCount(t, 1, "seatgate.bookings", attribute.String("source", "webhook"), func() {
		s.deliver(authorized)
		s.work()
		s.later() // a second look changes nothing
		s.work()
	})

	s = newShop(t)
	_, _, ref = s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	expectCount(t, 1, "seatgate.bookings", attribute.String("source", "polling"), func() {
		s.later()
		s.work()
	})
}

func TestWebhooksThatArriveTwiceAreCounted(t *testing.T) {
	testotel.Start()
	s := newShop(t)
	_, _, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	expectCount(t, 1, "seatgate.webhooks", attribute.String("result", "new"), func() { s.deliver(authorized) })
	expectCount(t, 1, "seatgate.webhooks", attribute.String("result", "duplicate"), func() { s.deliver(authorized) })
}

func TestFailedStepsAndRefusedCapturesAreCounted(t *testing.T) {
	testotel.Start()
	s := newShop(t)
	_, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	require.NoError(t, s.payments.ProcessWebhooks(t.Context()))

	s.fake.Break("capture", fakepay.ErrorBefore)
	expectCount(t, 1, "seatgate.payment.step_failures", attribute.String("status", "capture_pending"), func() {
		s.later()
		s.work()
	})
	s.fake.Fix("capture")
	s.fake.Change(ref, func(pi *fakepay.Intent) { pi.Status, pi.AmountCapturable = "canceled", 0 })
	before, found := testotel.Value(t, "seatgate.captures.refused")
	require.True(t, found, "it must exist before the first one, or Prometheus can't see it grow")
	s.later()
	s.work()
	require.Equal(t, "failed", s.state(h)[2])
	after, _ := testotel.Value(t, "seatgate.captures.refused")
	require.Equal(t, before+1, after)
}

func TestTheAuditPublishesWhatItFound(t *testing.T) {
	testotel.Start()
	s := newShop(t)
	user, h, ref := s.checkout()
	require.NoError(t, s.holds.Release(t.Context(), user, h.ID))
	s.work()
	s.takeMoney(ref)
	s.audit(1)
	violations, _ := testotel.Value(t, "seatgate.audit.violations")
	require.EqualValues(t, 1, violations)
	s.work() // the refund
	s.audit(0)
	violations, _ = testotel.Value(t, "seatgate.audit.violations")
	require.Zero(t, violations)
}
