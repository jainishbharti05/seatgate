package payment_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

const webhookSecret = "whsec_payment_test"

// shop is one event with a real database and a fake Stripe. Webhooks wait in
// a mailbox until a test delivers them, so each test decides which of them
// arrive, how often and in which order.
type shop struct {
	t        *testing.T
	pool     *pgxpool.Pool
	fake     *fakepay.Server
	holds    *hold.Service
	payments *payment.Service
	inbox    *payment.Inbox
	logs     *safeBuffer
	eventID  uuid.UUID
	seats    []int64

	mu      sync.Mutex
	mailbox []letter
}

type letter struct {
	kind, signature string
	body            []byte
}

// safeBuffer collects logs from several goroutines.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func newShop(t *testing.T) *shop {
	t.Helper()
	// The worker takes any due payment, so each test needs its own database.
	s := &shop{t: t, pool: testdb.OwnPool(t), logs: &safeBuffer{}}
	s.eventID, s.seats = testdb.NewEvent(t, s.pool, 300, 600, 4)

	postbox := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var event struct{ Type string }
		_ = json.Unmarshal(body, &event)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.mailbox = append(s.mailbox, letter{event.Type, r.Header.Get("Stripe-Signature"), body})
	}))
	t.Cleanup(postbox.Close)
	s.fake = fakepay.New(fakepay.Config{WebhookURL: postbox.URL, WebhookSecret: webhookSecret})
	server := httptest.NewServer(s.fake)
	t.Cleanup(server.Close)

	s.holds = hold.NewService(s.pool)
	s.payments = payment.NewService(s.pool, payment.NewStripe("sk_test_fake", server.URL), slog.New(slog.NewJSONHandler(s.logs, nil)))
	s.inbox = payment.NewInbox(s.pool, webhookSecret)
	return s
}

func (s *shop) hold() (user uuid.UUID, h hold.Hold) {
	s.t.Helper()
	user = testdb.NewUsers(s.t, s.pool, 1)[0]
	h, err := s.holds.Create(s.t.Context(), s.eventID, user, s.seats[:2])
	require.NoError(s.t, err)
	return user, h
}

// checkout holds two seats, starts paying and returns the PaymentIntent's id.
func (s *shop) checkout() (user uuid.UUID, h hold.Hold, ref string) {
	s.t.Helper()
	user, h = s.hold()
	_, _, err := s.payments.Checkout(s.t.Context(), "checkout-key", user, h.ID)
	require.NoError(s.t, err)
	return user, h, s.ref(h)
}

func (s *shop) ref(h hold.Hold) string {
	s.t.Helper()
	return testdb.QueryOne[string](s.t, s.pool, `SELECT provider_ref FROM payments WHERE hold_id = $1`, h.ID)
}

// letters returns the webhooks of one kind that Stripe has sent so far.
func (s *shop) letters(kind string) []letter {
	s.t.Helper()
	s.fake.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.mailbox), func(l letter) bool { return l.kind != kind })
}

func (s *shop) deliver(kind string) {
	s.t.Helper()
	letters := s.letters(kind)
	require.NotEmpty(s.t, letters, "Stripe has not sent %s", kind)
	for _, l := range letters {
		require.NoError(s.t, s.inbox.Receive(s.t.Context(), l.body, l.signature))
	}
}

const (
	authorized = "payment_intent.amount_capturable_updated"
	succeeded  = "payment_intent.succeeded"
)

// work runs the worker's two jobs once.
func (s *shop) work() {
	s.t.Helper()
	require.NoError(s.t, s.payments.ProcessWebhooks(s.t.Context()))
	require.NoError(s.t, s.payments.Work(s.t.Context()))
}

// later makes everything due that waits for a timer or a lease.
func (s *shop) later() {
	s.t.Helper()
	testdb.Exec(s.t, s.pool, `UPDATE payments SET next_attempt_at = now()`)
	testdb.Exec(s.t, s.pool, `UPDATE webhook_events SET next_attempt_at = now()`)
}

// state is what the database says about a hold: hold, booking, payment.
func (s *shop) state(h hold.Hold) [3]string {
	s.t.Helper()
	var got [3]string
	require.NoError(s.t, s.pool.QueryRow(s.t.Context(), `
		SELECT h.status, coalesce(b.status, 'none'), coalesce(p.status, 'none')
		FROM holds h LEFT JOIN bookings b ON b.hold_id = h.id LEFT JOIN payments p ON p.hold_id = h.id
		WHERE h.id = $1`, h.ID).Scan(&got[0], &got[1], &got[2]))
	return got
}

var bookedAndPaid = [3]string{"booked", "confirmed", "captured"}

// requireSold checks the only good end: one booking, one capture of the full
// amount, and nothing else at Stripe.
func (s *shop) requireSold(h hold.Hold) {
	s.t.Helper()
	require.Equal(s.t, bookedAndPaid, s.state(h))
	require.Equal(s.t, 1, testdb.QueryOne[int](s.t, s.pool, `SELECT count(*) FROM bookings`))
	require.Equal(s.t, 2, testdb.QueryOne[int](s.t, s.pool, `SELECT count(*) FROM booking_seats`))
	pi := s.fake.Intent(s.ref(h))
	require.Equal(s.t, "succeeded", pi.Status)
	require.EqualValues(s.t, h.TotalCents, pi.AmountReceived)
	require.Zero(s.t, pi.AmountRefunded)
	require.Len(s.t, s.letters(succeeded), 1, "captures")
	testdb.RequireCleanAudits(s.t, s.pool)
}

// requireSeatsFree checks that someone else can have the seats at once.
func (s *shop) requireSeatsFree(h hold.Hold) {
	s.t.Helper()
	_, err := s.holds.Create(s.t.Context(), s.eventID, testdb.NewUsers(s.t, s.pool, 1)[0], h.SeatIDs)
	require.NoError(s.t, err)
	testdb.RequireCleanAudits(s.t, s.pool)
}

func (s *shop) expire(h hold.Hold) {
	s.t.Helper()
	testdb.Exec(s.t, s.pool, `UPDATE holds SET expires_at = now() - interval '1 second' WHERE id = $1`, h.ID)
}

// --- Checkout ---

func TestCheckoutExtendsTheHoldAndCreatesOnePayment(t *testing.T) {
	s := newShop(t)
	user, h := s.hold()
	c, replayed, err := s.payments.Checkout(t.Context(), "first-key", user, h.ID)
	require.NoError(t, err)
	require.False(t, replayed)
	require.EqualValues(t, 2*testdb.SeatPrice, c.AmountCents)
	require.Equal(t, "usd", c.Currency)
	require.WithinDuration(t, time.Now().Add(600*time.Second), c.ExpiresAt, 10*time.Second)
	pi := s.fake.Intent(s.ref(h))
	require.Equal(t, pi.ClientSecret, c.ClientSecret)
	require.Equal(t, c.AmountCents, pi.Amount)
	require.Equal(t, c.PaymentID.String(), pi.Metadata["payment_id"])

	// The same click again, and a click in another tab.
	again, replayed, err := s.payments.Checkout(t.Context(), "first-key", user, h.ID)
	require.NoError(t, err)
	require.True(t, replayed)
	require.Equal(t, c, again)
	other, replayed, err := s.payments.Checkout(t.Context(), "other-key", user, h.ID)
	require.NoError(t, err)
	require.False(t, replayed)
	require.Equal(t, c, other)
	require.Len(t, s.fake.Intents(), 1)

	// Card data and secrets stay out of the database.
	require.Zero(t, testdb.QueryOne[int](t, s.pool,
		`SELECT count(*) FROM idempotency_keys WHERE response_body::text LIKE '%secret%'`))
}

func TestCheckoutManyTimesAtOnceGivesOnePayment(t *testing.T) {
	s := newShop(t)
	user, h := s.hold()
	secrets := make([]string, 30)
	var g errgroup.Group
	for i := range secrets {
		g.Go(func() error {
			key := "same-key"
			if i%2 == 0 {
				key = uuid.New().String()
			}
			c, _, err := s.payments.Checkout(t.Context(), key, user, h.ID)
			secrets[i] = c.ClientSecret
			return err
		})
	}
	require.NoError(t, g.Wait())
	require.Len(t, slices.Compact(secrets), 1)
	require.Len(t, s.fake.Intents(), 1)
	require.Equal(t, 1, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM payments`))
}

func TestCheckoutRefusals(t *testing.T) {
	s := newShop(t)
	user, h := s.hold()
	stranger := testdb.NewUsers(t, s.pool, 1)[0]
	_, _, err := s.payments.Checkout(t.Context(), "some-key", stranger, h.ID)
	require.ErrorIs(t, err, hold.ErrNotFound)

	s.expire(h) // but no sweep
	_, _, err = s.payments.Checkout(t.Context(), "some-key", user, h.ID)
	require.ErrorIs(t, err, payment.ErrHoldEnded)
	require.Empty(t, s.fake.Intents())

	user, h, ref := s.checkout()
	_, _, err = s.payments.Checkout(t.Context(), "checkout-key", user, uuid.New())
	require.ErrorIs(t, err, idempotency.ErrKeyReused)
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	s.work()
	for _, key := range []string{"checkout-key", "new-key-1"} {
		_, _, err = s.payments.Checkout(t.Context(), key, user, h.ID)
		require.ErrorIs(t, err, hold.ErrAlreadyBooked)
	}
}

func TestCheckoutAfterReleasingIsRefusedEvenWithTheOldKey(t *testing.T) {
	s := newShop(t)
	user, h, _ := s.checkout()
	require.NoError(t, s.holds.Release(t.Context(), user, h.ID))
	for _, key := range []string{"checkout-key", "new-key-1"} {
		_, _, err := s.payments.Checkout(t.Context(), key, user, h.ID)
		require.ErrorIs(t, err, payment.ErrHoldEnded)
	}
}

// --- The acceptance check of day 4 ---

func TestWebhooksInAnyShapeGiveOneBookingAndOneCapture(t *testing.T) {
	t.Run("once", func(t *testing.T) {
		s := newShop(t)
		_, h, ref := s.checkout()
		require.NoError(t, s.fake.Pay(ref))
		s.deliver(authorized)
		s.work()
		s.requireSold(h)
	})
	t.Run("duplicated", func(t *testing.T) {
		s := newShop(t)
		_, h, ref := s.checkout()
		require.NoError(t, s.fake.Pay(ref))
		s.deliver(authorized)
		s.deliver(authorized) // before it is processed
		s.work()
		s.deliver(authorized) // and after
		s.later()
		s.work()
		s.requireSold(h)
		require.Equal(t, 1, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM webhook_events`))
	})
	t.Run("two events for one payment", func(t *testing.T) {
		s := newShop(t)
		_, h, ref := s.checkout()
		require.NoError(t, s.fake.Pay(ref))
		s.deliver(authorized)
		s.work()
		// The same news under another event id, which the inbox can't catch.
		testdb.Exec(t, s.pool, `INSERT INTO webhook_events (event_id, type, payload) SELECT 'evt_copy', type, payload FROM webhook_events`)
		s.work()
		s.requireSold(h)
	})
	t.Run("missing", func(t *testing.T) {
		s := newShop(t)
		_, h, ref := s.checkout()
		require.NoError(t, s.fake.Pay(ref))
		s.work()
		require.Equal(t, [3]string{"paying", "none", "requires_payment"}, s.state(h), "the worker asks Stripe only after a while")
		s.later()
		s.work() // asks Stripe and books
		s.work() // captures
		s.requireSold(h)
	})
	t.Run("out of order", func(t *testing.T) {
		s := newShop(t)
		_, h, ref := s.checkout()
		require.NoError(t, s.fake.Pay(ref))
		s.later()
		s.work()
		s.work()
		s.deliver(succeeded) // first the last one
		s.work()
		s.deliver(authorized)
		s.work()
		s.requireSold(h)
	})
}

func TestManyWorkersAtOnceGiveOneBookingAndOneCapture(t *testing.T) {
	s := newShop(t)
	_, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	testdb.Exec(t, s.pool, `
		INSERT INTO webhook_events (event_id, type, payload)
		SELECT 'evt_' || n, type, payload FROM webhook_events, generate_series(1, 200) n`)
	s.later()
	var g errgroup.Group
	for range 10 {
		g.Go(func() error {
			for range 10 {
				if err := errors.Join(s.payments.ProcessWebhooks(t.Context()), s.payments.Work(t.Context())); err != nil {
					return err
				}
			}
			return nil
		})
	}
	require.NoError(t, g.Wait())
	s.requireSold(h)
	require.Zero(t, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM webhook_events WHERE processed_at IS NULL`))
}

// --- Cards and amounts ---

func TestADeclinedCardAndThenAGoodOne(t *testing.T) {
	s := newShop(t)
	user, h, ref := s.checkout()
	require.Error(t, s.fake.Decline(ref))
	s.deliver("payment_intent.payment_failed")
	s.later()
	s.work()
	require.Equal(t, [3]string{"paying", "none", "requires_payment"}, s.state(h))

	c, _, err := s.payments.Checkout(t.Context(), "second-try", user, h.ID)
	require.NoError(t, err)
	require.Equal(t, s.fake.Intent(ref).ClientSecret, c.ClientSecret)
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	s.work()
	s.requireSold(h)
}

func TestAWrongAmountOrCurrencyIsNeverBooked(t *testing.T) {
	for name, edit := range map[string]func(*fakepay.Intent){
		"amount":   func(pi *fakepay.Intent) { pi.AmountCapturable-- },
		"currency": func(pi *fakepay.Intent) { pi.Currency = "eur" },
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			_, h, ref := s.checkout()
			require.NoError(t, s.fake.Pay(ref))
			s.fake.Change(ref, edit)
			s.later()
			s.work()
			s.work()
			require.Equal(t, [3]string{"released", "none", "canceled"}, s.state(h))
			require.Equal(t, "canceled", s.fake.Intent(ref).Status)
			require.Contains(t, s.logs.String(), `"level":"ERROR"`)
			s.requireSeatsFree(h)
		})
	}
}

// --- The hold ends first ---

func TestPaymentThatArrivesAfterTheHoldEndedIsNotTaken(t *testing.T) {
	ends := map[string]func(*shop, uuid.UUID, hold.Hold){
		"expired": func(s *shop, _ uuid.UUID, h hold.Hold) {
			s.expire(h)
			_, err := s.holds.Sweep(s.t.Context())
			require.NoError(s.t, err)
		},
		"released": func(s *shop, user uuid.UUID, h hold.Hold) {
			require.NoError(s.t, s.holds.Release(s.t.Context(), user, h.ID))
		},
	}
	for want, end := range ends {
		t.Run(want, func(t *testing.T) {
			s := newShop(t)
			user, h, ref := s.checkout()
			require.NoError(t, s.fake.Pay(ref))
			end(s, user, h)
			s.deliver(authorized)
			s.work()
			require.Equal(t, [3]string{want, "none", "canceled"}, s.state(h))
			require.Equal(t, "canceled", s.fake.Intent(ref).Status)
			require.Empty(t, s.letters(succeeded))
			s.requireSeatsFree(h)
		})
	}
}

// Until a hold that is being paid for has really ended, nobody may be told that
// it has. The payment could still win.
func TestAPaymentForASeatThatIsAlreadySoldIsNotTaken(t *testing.T) {
	s := newShop(t)
	_, h, ref := s.checkout()
	// The claims make this impossible, so the test sells a seat behind their back.
	other := testdb.QueryOne[uuid.UUID](t, s.pool, `
		WITH hold AS (
			INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
			VALUES ($1, $2, 'released', 5000, now()) RETURNING id, event_id, user_id
		)
		INSERT INTO bookings (hold_id, event_id, user_id, status, total_cents)
		SELECT id, event_id, user_id, 'confirmed', 5000 FROM hold RETURNING id`, s.eventID, testdb.NewUsers(t, s.pool, 1)[0])
	testdb.Exec(t, s.pool, `INSERT INTO booking_seats (seat_id, booking_id) VALUES ($1, $2)`, h.SeatIDs[0], other)

	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	s.work()
	require.Equal(t, [3]string{"released", "none", "canceled"}, s.state(h))
	require.Equal(t, "canceled", s.fake.Intent(ref).Status)
	require.Contains(t, s.logs.String(), "already sold")
}

func TestAHoldBeingPaidForIsNotShownAsExpiredTooEarly(t *testing.T) {
	s := newShop(t)
	user, h, _ := s.checkout()
	s.expire(h)
	got, err := s.holds.Get(t.Context(), user, h.ID)
	require.NoError(t, err)
	require.Equal(t, "paying", got.Status)
	_, err = s.holds.Sweep(t.Context())
	require.NoError(t, err)
	got, err = s.holds.Get(t.Context(), user, h.ID)
	require.NoError(t, err)
	require.Equal(t, "expired", got.Status)
}

// Nobody else can own the seats until the hold's status changes, so a payment
// that beats the sweeper counts.
func TestPaymentBeatsALateSweeper(t *testing.T) {
	s := newShop(t)
	_, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.expire(h)
	s.deliver(authorized)
	s.work()
	_, err := s.holds.Sweep(t.Context())
	require.NoError(t, err)
	s.requireSold(h)
}

func TestSweeperAndPaymentRace(t *testing.T) {
	s := newShop(t)
	outcomes := map[string]int{}
	for range 60 {
		eventID, seats := testdb.NewEvent(t, s.pool, 300, 600, 1)
		user := testdb.NewUsers(t, s.pool, 1)[0]
		h, err := s.holds.Create(t.Context(), eventID, user, seats)
		require.NoError(t, err)
		_, _, err = s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
		require.NoError(t, err)
		require.NoError(t, s.fake.Pay(s.ref(h)))
		s.expire(h)
		for _, l := range s.letters(authorized) {
			require.NoError(t, s.inbox.Receive(t.Context(), l.body, l.signature))
		}

		start := make(chan struct{})
		var g errgroup.Group
		g.Go(func() error { <-start; return s.payments.ProcessWebhooks(t.Context()) })
		g.Go(func() error {
			<-start
			time.Sleep(rand.N(4 * time.Millisecond)) // the sweeper has less to do and would nearly always win
			_, err := s.holds.Sweep(t.Context())
			return err
		})
		close(start)
		require.NoError(t, g.Wait())
		s.work()

		state, paid := s.state(h), s.fake.Intent(s.ref(h)).Status
		switch state[0] {
		case "booked":
			require.Equal(t, bookedAndPaid, state)
			require.Equal(t, "succeeded", paid)
		default:
			require.Equal(t, [3]string{"expired", "none", "canceled"}, state)
			require.Equal(t, "canceled", paid)
		}
		outcomes[state[0]]++
	}
	t.Logf("outcomes: %v", outcomes)
	testdb.RequireCleanAudits(t, s.pool)
}

// --- Stripe fails ---

func TestCheckoutSurvivesAnErrorFromStripe(t *testing.T) {
	for name, fault := range map[string]fakepay.Fault{
		"error before": fakepay.ErrorBefore, "error after": fakepay.ErrorAfter, "lost answer": fakepay.LostAnswer,
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			user, h := s.hold()
			s.fake.Break("create", fault)
			_, _, err := s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
			require.ErrorIs(t, err, payment.ErrProvider)
			require.Equal(t, [3]string{"paying", "none", "creating"}, s.state(h))

			// Stripe would replay a stored 500, so this only works with a new key.
			s.fake.Fix("create")
			c, replayed, err := s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
			require.NoError(t, err)
			require.True(t, replayed)
			require.Equal(t, s.fake.Intent(s.ref(h)).ClientSecret, c.ClientSecret)
			require.NoError(t, s.fake.Pay(s.ref(h)))
			s.deliver(authorized)
			s.work()
			s.requireSold(h)
		})
	}
}

func TestTheWorkerFinishesACheckoutThatDied(t *testing.T) {
	s := newShop(t)
	user, h := s.hold()
	s.fake.Break("create", fakepay.LostAnswer)
	_, _, err := s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
	require.ErrorIs(t, err, payment.ErrProvider)
	s.fake.Fix("create")
	s.later()
	s.work()
	require.Equal(t, [3]string{"paying", "none", "requires_payment"}, s.state(h))
	require.Len(t, s.fake.Intents(), 1, "the same key must not create a second PaymentIntent")
}

func TestAHoldThatEndsWhileStripeCreatesThePayment(t *testing.T) {
	for name, alreadyMarked := range map[string]bool{"before the worker looked": false, "after the worker looked": true} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			user, h := s.hold()
			s.fake.Break("create", fakepay.LostAnswer)
			_, _, err := s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
			require.ErrorIs(t, err, payment.ErrProvider)
			s.fake.Fix("create")

			// Another process read the row before the hold ended.
			p := s.payments.Reload(t, h.ID)
			require.NoError(t, s.holds.Release(t.Context(), user, h.ID))
			if alreadyMarked {
				s.work()
				require.Equal(t, "canceled", s.state(h)[2])
			}
			require.NoError(t, s.payments.CreateIntent(t, p))
			s.work()
			require.Equal(t, [3]string{"released", "none", "canceled"}, s.state(h))
			require.Equal(t, "canceled", s.fake.Intents()[0].Status)
		})
	}
}

func TestCaptureSurvivesAnErrorFromStripe(t *testing.T) {
	for name, fault := range map[string]fakepay.Fault{
		"error before": fakepay.ErrorBefore, "error after": fakepay.ErrorAfter, "lost answer": fakepay.LostAnswer,
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			_, h, ref := s.checkout()
			require.NoError(t, s.fake.Pay(ref))
			s.fake.Break("capture", fault)
			s.deliver(authorized)
			s.work()
			s.fake.Fix("capture")
			s.later()
			s.work()
			s.requireSold(h)
		})
	}
}

func TestCancelSurvivesAnErrorFromStripe(t *testing.T) {
	for name, fault := range map[string]fakepay.Fault{
		"error before": fakepay.ErrorBefore, "error after": fakepay.ErrorAfter, "lost answer": fakepay.LostAnswer,
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			user, h, ref := s.checkout()
			require.NoError(t, s.fake.Pay(ref))
			require.NoError(t, s.holds.Release(t.Context(), user, h.ID))
			s.fake.Break("cancel", fault)
			s.work()
			s.fake.Fix("cancel")
			s.later()
			s.work()
			require.Equal(t, [3]string{"released", "none", "canceled"}, s.state(h))
			require.Equal(t, "canceled", s.fake.Intent(ref).Status)
		})
	}
}

// Stripe is down for everything, so not even the current state is known.
func TestNothingIsDecidedWhileStripeIsDown(t *testing.T) {
	s := newShop(t)
	_, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.fake.Break("capture", fakepay.LostAnswer)
	s.fake.Break("get", fakepay.ErrorBefore)
	s.deliver(authorized)
	s.work()
	require.Equal(t, [3]string{"booked", "pending_capture", "capture_pending"}, s.state(h))
	require.NotContains(t, s.logs.String(), "_secret_", "client secrets must not be logged")
	s.fake.Fix("capture")
	s.fake.Fix("get")
	s.later()
	s.work()
	s.requireSold(h)
}

// A worker took the payment and died. Its lease runs out after 30 seconds.
func TestAnotherWorkerTakesOverWhenALeaseRunsOut(t *testing.T) {
	s := newShop(t)
	_, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	require.NoError(t, s.payments.ProcessWebhooks(t.Context()))
	testdb.Exec(t, s.pool, `UPDATE payments SET attempts = attempts + 1, next_attempt_at = now() + interval '30 seconds'`)

	s.work()
	require.Equal(t, [3]string{"booked", "pending_capture", "capture_pending"}, s.state(h), "the lease was ignored")
	s.later()
	s.work()
	s.requireSold(h)
}

func TestACaptureRefusedForGoodGivesTheSeatsBack(t *testing.T) {
	for name, status := range map[string]string{
		"authorization voided": "canceled", "card needed again": "requires_payment_method",
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			_, h, ref := s.checkout()
			require.NoError(t, s.fake.Pay(ref))
			s.deliver(authorized)
			require.NoError(t, s.payments.ProcessWebhooks(t.Context()))
			s.fake.Change(ref, func(pi *fakepay.Intent) { pi.Status, pi.AmountCapturable = status, 0 })
			s.work()
			require.Equal(t, [3]string{"released", "capture_failed", "failed"}, s.state(h))
			require.Equal(t, "canceled", s.fake.Intent(ref).Status, "nobody can pay for these seats any more")
			require.Zero(t, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM booking_seats`))
			require.Contains(t, s.logs.String(), `"level":"ERROR"`)
			s.requireSeatsFree(h)
		})
	}
}

// It should be impossible, but someone can capture by hand in the dashboard.
func TestMoneyTakenWithoutABookingIsRefunded(t *testing.T) {
	s := newShop(t)
	user, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.fake.Change(ref, func(pi *fakepay.Intent) {
		pi.Status, pi.AmountReceived, pi.AmountCapturable = "succeeded", pi.Amount, 0
	})
	require.NoError(t, s.holds.Release(t.Context(), user, h.ID))
	s.fake.Break("refund", fakepay.LostAnswer)
	s.work() // finds out
	s.work() // refunds, but the answer is lost
	s.fake.Fix("refund")
	s.later()
	s.work()
	require.Equal(t, [3]string{"released", "none", "refunded"}, s.state(h))
	require.Positive(t, s.fake.Intent(ref).AmountRefunded)
}

// --- Webhook inbox ---

func TestInboxRefusesWhatStripeDidNotSign(t *testing.T) {
	s := newShop(t)
	_, _, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	l := s.letters(authorized)[0]
	forged := bytes.Replace(l.body, []byte(ref), []byte("pi_someone_else"), 1)
	old := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
		Payload: l.body, Secret: webhookSecret, Timestamp: time.Now().Add(-time.Hour),
	})
	wrongKey := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: l.body, Secret: "whsec_other"})
	for name, c := range map[string]letter{
		"changed body": {body: forged, signature: l.signature},
		"no signature": {body: l.body},
		"old":          {body: l.body, signature: old.Header},
		"wrong secret": {body: l.body, signature: wrongKey.Header},
	} {
		require.ErrorIs(t, s.inbox.Receive(t.Context(), c.body, c.signature), payment.ErrInvalidWebhook, name)
	}
	require.Zero(t, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM webhook_events`))
}

func TestInboxKeepsNoSecretsAndSkipsWhatItDoesNotUse(t *testing.T) {
	s := newShop(t)
	_, _, ref := s.checkout()
	require.Error(t, s.fake.Decline(ref))
	s.deliver("payment_intent.payment_failed")
	require.Zero(t, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM webhook_events`))
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	stored := testdb.QueryOne[string](t, s.pool, `SELECT payload::text FROM webhook_events`)
	require.Contains(t, stored, ref)
	require.False(t, strings.Contains(stored, "_secret_"), "the client secret was stored")
}

// Another project can share the Stripe sandbox.
func TestAnEventForAnUnknownPaymentIsSetAside(t *testing.T) {
	s := newShop(t)
	body, err := json.Marshal(map[string]any{
		"id": "evt_foreign", "object": "event", "api_version": stripe.APIVersion, "type": authorized,
		"data": map[string]any{"object": map[string]any{"id": "pi_foreign", "status": "requires_capture"}},
	})
	require.NoError(t, err)
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: webhookSecret})
	require.NoError(t, s.inbox.Receive(t.Context(), body, signed.Header))
	s.work()
	require.Equal(t, 1, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM webhook_events WHERE processed_at IS NOT NULL`))
}

func TestOldWebhooksAreForgottenOnceTheyAreProcessed(t *testing.T) {
	s := newShop(t)
	testdb.Exec(t, s.pool, `
		INSERT INTO webhook_events (event_id, type, payload, processed_at) VALUES
			('evt_old', 'x', '{}', now() - interval '31 days'),
			('evt_new', 'x', '{}', now() - interval '29 days')`)
	testdb.Exec(t, s.pool, `
		INSERT INTO webhook_events (event_id, type, payload, received_at) VALUES ('evt_stuck', 'x', '{}', now() - interval '1 year')`)
	deleted, err := s.payments.DeleteOldWebhooks(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)
	require.Equal(t, "evt_new evt_stuck", testdb.QueryOne[string](t, s.pool, `SELECT string_agg(event_id, ' ' ORDER BY event_id) FROM webhook_events`))
}
