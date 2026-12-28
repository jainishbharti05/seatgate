package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// These tests start the api and the worker as real processes and end them with
// SIGKILL, which no program can catch, at each step of a payment. Then a new
// process has to finish the work. `make test-crash` runs them.

const (
	runAsVariable = "SEATGATE_TEST_RUN_AS"
	crashSecret   = "whsec_crash_test"
	crashTokenKey = "another key that only the crash tests use"
)

// theatre is a database, a fake Stripe and the way webhooks get in.
type theatre struct {
	t        *testing.T
	pool     *pgxpool.Pool
	fake     *fakepay.Server
	holds    *hold.Service
	payments *payment.Service
	env      []string
}

func newTheatre(t *testing.T, webhooksLost float64) *theatre {
	t.Helper()
	th := &theatre{t: t, pool: testdb.OwnPool(t)}
	inbox := payment.NewInbox(th.pool, crashSecret)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if inbox.Receive(r.Context(), body, r.Header.Get("Stripe-Signature")) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(receiver.Close)
	th.fake = fakepay.New(fakepay.Config{WebhookURL: receiver.URL, WebhookSecret: crashSecret, DropRate: webhooksLost})
	server := httptest.NewServer(th.fake)
	t.Cleanup(server.Close)

	th.holds = hold.NewService(th.pool)
	th.payments = payment.NewService(th.pool, payment.NewStripe("sk_test_fake", server.URL), slog.New(slog.DiscardHandler))
	th.env = append(os.Environ(),
		"DATABASE_URL="+th.pool.Config().ConnString(),
		"STRIPE_SECRET_KEY=sk_test_fake", "STRIPE_API_BASE="+server.URL, "STRIPE_WEBHOOK_SECRET="+crashSecret,
		"SESSION_KEY=a key that only the crash tests use", "INSECURE_COOKIES=true", "SKIP_SIGN_IN_CODE=true",
		"TICKET_KEY=a key that only the crash tests use", "PUBLIC_URL=http://localhost:8080",
		// Nobody listens there. Buying must work without Redis.
		"TOKEN_KEY="+crashTokenKey, "REDIS_URL=redis://127.0.0.1:1",
	)
	return th
}

type process struct {
	cmd    *exec.Cmd
	exited chan struct{}
}

func (th *theatre) startProcess(command string, env ...string) *process {
	th.t.Helper()
	p := &process{cmd: exec.Command(os.Args[0]), exited: make(chan struct{})}
	p.cmd.Env = append(append(th.env, env...), runAsVariable+"="+command)
	require.NoError(th.t, p.cmd.Start())
	go func() {
		_ = p.cmd.Wait() // always an error, because it was killed
		close(p.exited)
	}()
	th.t.Cleanup(p.kill)
	return p
}

// kill returns when the process is gone.
func (p *process) kill() {
	_ = p.cmd.Process.Kill()
	<-p.exited
}

type purchase struct {
	user uuid.UUID
	h    hold.Hold
	ref  string
}

func (th *theatre) hold() (uuid.UUID, hold.Hold) {
	th.t.Helper()
	eventID, seats := testdb.NewEvent(th.t, th.pool, 300, 600, 2)
	user := testdb.NewUsers(th.t, th.pool, 1)[0]
	h, err := th.holds.Create(th.t.Context(), eventID, user, seats)
	require.NoError(th.t, err)
	return user, h
}

func (th *theatre) checkout() purchase {
	th.t.Helper()
	user, h := th.hold()
	_, _, err := th.payments.Checkout(th.t.Context(), "checkout-key", user, h.ID)
	require.NoError(th.t, err)
	return purchase{user, h, th.ref(h)}
}

func (th *theatre) ref(h hold.Hold) string {
	th.t.Helper()
	return testdb.QueryOne[string](th.t, th.pool, `SELECT provider_ref FROM payments WHERE hold_id = $1`, h.ID)
}

func (th *theatre) state(h hold.Hold) string {
	th.t.Helper()
	return testdb.QueryOne[string](th.t, th.pool, `
		SELECT concat_ws(' ', h.status, coalesce(b.status, 'none'), coalesce(p.status, 'none'))
		FROM holds h LEFT JOIN bookings b ON b.hold_id = h.id LEFT JOIN payments p ON p.hold_id = h.id
		WHERE h.id = $1`, h.ID)
}

// skipLeases saves the 30 seconds until a dead worker's work is due again.
func (th *theatre) skipLeases() {
	th.t.Helper()
	testdb.Exec(th.t, th.pool, `UPDATE payments SET next_attempt_at = now()`)
	testdb.Exec(th.t, th.pool, `UPDATE webhook_events SET next_attempt_at = now()`)
}

func (th *theatre) eventually(h hold.Hold, want string) {
	th.t.Helper()
	require.EventuallyWithT(th.t, func(c *assert.CollectT) {
		assert.Equal(c, want, th.state(h))
	}, 20*time.Second, 50*time.Millisecond)
}

func eventuallyTrue(t *testing.T, what string, f func() bool) {
	t.Helper()
	require.Eventually(t, f, 20*time.Second, 10*time.Millisecond, what)
}

func waitFor(t *testing.T, what string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		require.FailNow(t, "never happened: "+what)
	}
}

const (
	sold     = "booked confirmed captured"
	canceled = "released none canceled"
	refunded = "released none refunded"
)

// killWorkerAt starts a worker and kills it during the given call to Stripe.
func (th *theatre) killWorkerAt(operation string, when fakepay.Moment) {
	th.t.Helper()
	var worker *process
	started, killed := make(chan struct{}), make(chan struct{})
	th.fake.Interrupt(operation, when, func() {
		<-started
		worker.kill()
		close(killed)
	})
	worker = th.startProcess("worker")
	close(started)
	waitFor(th.t, "a call to "+operation, killed)
}

func TestCrashOfTheWorker(t *testing.T) {
	moments := map[string]fakepay.Moment{"asked": fakepay.Before, "done but not recorded": fakepay.After}

	for name, when := range moments {
		t.Run("capture "+name, func(t *testing.T) {
			th := newTheatre(t, 0)
			p := th.checkout()
			require.NoError(t, th.fake.Pay(p.ref))
			th.fake.Wait()
			th.killWorkerAt("capture", when)
			require.Equal(t, "booked pending_capture capture_pending", th.state(p.h))
			th.skipLeases()
			th.startProcess("worker")
			th.requireSoldOnce(p)
		})
		t.Run("cancel "+name, func(t *testing.T) {
			th := newTheatre(t, 0)
			p := th.checkout()
			require.NoError(t, th.fake.Pay(p.ref))
			require.NoError(t, th.holds.Release(t.Context(), p.user, p.h.ID))
			th.killWorkerAt("cancel", when)
			require.Equal(t, "released none cancel_pending", th.state(p.h))
			th.skipLeases()
			th.startProcess("worker")
			th.eventually(p.h, canceled)
			require.Equal(t, "canceled", th.fake.Intent(p.ref).Status)
			testdb.RequireCleanAudits(t, th.pool)
		})
		t.Run("refund "+name, func(t *testing.T) {
			th := newTheatre(t, 0)
			p := th.checkout()
			th.fake.Change(p.ref, func(pi *fakepay.Intent) { pi.Status, pi.AmountReceived = "succeeded", pi.Amount })
			require.NoError(t, th.holds.Release(t.Context(), p.user, p.h.ID))
			th.killWorkerAt("refund", when)
			require.Equal(t, "released none refund_pending", th.state(p.h))
			th.skipLeases()
			th.startProcess("worker")
			th.eventually(p.h, refunded)
			require.Equal(t, p.h.TotalCents, th.fake.Intent(p.ref).AmountRefunded)
		})
		t.Run("refund of a canceled booking "+name, func(t *testing.T) {
			th := newTheatre(t, 0)
			p := th.checkout()
			require.NoError(t, th.fake.Pay(p.ref))
			seller := th.startProcess("worker")
			th.eventually(p.h, sold)
			seller.kill()
			id := testdb.QueryOne[uuid.UUID](t, th.pool, `SELECT id FROM bookings`)
			_, err := booking.NewService(th.pool, ticket.NewCodes([]byte("unused"))).Cancel(t.Context(), p.user, id)
			require.NoError(t, err)
			th.killWorkerAt("refund", when)
			require.Equal(t, "released canceled refund_pending", th.state(p.h))
			th.skipLeases()
			th.startProcess("worker")
			th.eventually(p.h, "released canceled refunded")
			require.Equal(t, p.h.TotalCents, th.fake.Intent(p.ref).AmountRefunded)
			testdb.RequireCleanAudits(t, th.pool)
		})
		t.Run("create "+name, func(t *testing.T) {
			th := newTheatre(t, 0)
			user, h := th.hold()
			th.fake.Break("create", fakepay.ErrorBefore) // so that the worker has to do it
			_, _, err := th.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
			require.ErrorIs(t, err, payment.ErrProvider)
			th.fake.Fix("create")
			th.skipLeases()
			th.killWorkerAt("create", when)
			require.Equal(t, "paying none creating", th.state(h))
			th.skipLeases()
			th.startProcess("worker")
			th.eventually(h, "paying none requires_payment")
			p := purchase{user, h, th.ref(h)}
			require.NoError(t, th.fake.Pay(p.ref))
			th.requireSoldOnce(p)
		})
	}

	t.Run("authorization seen but not booked", func(t *testing.T) {
		th := newTheatre(t, 1) // so that the worker has to ask
		p := th.checkout()
		require.NoError(t, th.fake.Pay(p.ref))
		th.skipLeases()
		th.killWorkerAt("get", fakepay.After)
		require.Equal(t, "paying none requires_payment", th.state(p.h))
		th.skipLeases()
		th.startProcess("worker")
		th.requireSoldOnce(p)
	})

	t.Run("in the middle of booking", func(t *testing.T) {
		th := newTheatre(t, 0)
		p := th.checkout()
		require.NoError(t, th.fake.Pay(p.ref))
		th.fake.Wait()
		// The test holds the lock that the worker needs, so it stops halfway.
		letGo := th.lock(`SELECT FROM holds WHERE id = $1 FOR UPDATE`, p.h.ID)
		worker := th.startProcess("worker")
		th.waitUntilBlocked()
		worker.kill()
		letGo()
		require.Equal(t, "paying none requires_payment", th.state(p.h))
		th.skipLeases()
		th.startProcess("worker")
		th.requireSoldOnce(p)
	})

	t.Run("booked but the webhook is not marked", func(t *testing.T) {
		th := newTheatre(t, 0)
		p := th.checkout()
		require.NoError(t, th.fake.Pay(p.ref))
		th.fake.Wait()
		// First it waits for the hold, and then for the webhook.
		letHoldGo := th.lock(`SELECT FROM holds WHERE id = $1 FOR UPDATE`, p.h.ID)
		worker := th.startProcess("worker")
		th.waitUntilBlocked()
		letWebhookGo := th.lock(`SELECT FROM webhook_events FOR UPDATE`)
		letHoldGo()
		eventuallyTrue(t, "booked", func() bool { return strings.HasPrefix(th.state(p.h), "booked") })
		th.waitUntilBlocked()
		worker.kill()
		// Postgres would still finish the statement that is waiting.
		testdb.Exec(t, th.pool, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`)
		letWebhookGo()
		require.Equal(t, 1, testdb.QueryOne[int](t, th.pool, `SELECT count(*) FROM webhook_events WHERE type LIKE '%capturable%' AND processed_at IS NULL`))
		th.skipLeases()
		th.startProcess("worker")
		th.requireSoldOnce(p)
	})
}

// lock runs a statement that locks rows, and keeps them locked until the
// returned function is called.
func (th *theatre) lock(sql string, args ...any) (letGo func()) {
	th.t.Helper()
	tx, err := th.pool.BeginTx(th.t.Context(), pgx.TxOptions{})
	require.NoError(th.t, err)
	_, err = tx.Exec(th.t.Context(), sql, args...)
	require.NoError(th.t, err)
	return func() { require.NoError(th.t, tx.Rollback(context.Background())) }
}

func (th *theatre) waitUntilBlocked() {
	th.t.Helper()
	eventuallyTrue(th.t, "the worker waits for a lock", func() bool {
		return testdb.QueryOne[bool](th.t, th.pool, `
			SELECT count(*) > 0 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`)
	})
}

func (th *theatre) requireSoldOnce(purchases ...purchase) {
	th.t.Helper()
	for _, p := range purchases {
		th.eventually(p.h, sold)
	}
	require.Equal(th.t, len(purchases), testdb.QueryOne[int](th.t, th.pool, `SELECT count(*) FROM bookings`))
	var paid int
	for _, pi := range th.fake.Intents() {
		if pi.Status == "succeeded" {
			paid++
			require.Equal(th.t, pi.Amount, pi.AmountReceived)
			require.Zero(th.t, pi.AmountRefunded)
		}
	}
	require.Equal(th.t, len(purchases), paid, "captures")
	// This worker has no mail server, so every email is still there.
	require.Equal(th.t, len(purchases), testdb.QueryOne[int](th.t, th.pool, `SELECT count(*) FROM emails`))
	testdb.RequireCleanAudits(th.t, th.pool)
}

// The api dies while it starts a payment. The shopper's browser sends the
// request again, or the shopper is gone and the worker clears up.
func TestCrashOfTheAPI(t *testing.T) {
	for name, when := range map[string]fakepay.Moment{"before Stripe hears of it": fakepay.Before, "after Stripe has done it": fakepay.After} {
		t.Run(name, func(t *testing.T) {
			th := newTheatre(t, 0)
			eventID, seats := testdb.NewEvent(t, th.pool, 300, 600, 2)
			api, url := th.startAPI()
			jar, err := cookiejar.New(nil)
			require.NoError(t, err)
			browser := &http.Client{Jar: jar, Timeout: 10 * time.Second}
			admission := ""
			post := func(url, body string) (*http.Response, error) {
				req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
				require.NoError(t, err)
				req.Header.Set("Idempotency-Key", "key for "+req.URL.Path)
				req.Header.Set("X-Admission-Token", admission)
				res, err := browser.Do(req)
				if err == nil {
					res.Body.Close()
				}
				return res, err
			}
			res, err := post(url+"/api/session", `{"email":"crash@example.com"}`)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, res.StatusCode)
			admission, err = waitroom.NewTokens([]byte(crashTokenKey)).NewAdmission(
				eventID, testdb.QueryOne[uuid.UUID](t, th.pool, `SELECT id FROM users`), time.Now().Add(time.Minute))
			require.NoError(t, err)
			res, err = post(url+"/api/events/"+eventID.String()+"/holds", fmt.Sprintf(`{"seat_ids":[%d,%d]}`, seats[0], seats[1]))
			require.NoError(t, err)
			require.Equal(t, http.StatusCreated, res.StatusCode)
			h := hold.Hold{ID: testdb.QueryOne[uuid.UUID](t, th.pool, `SELECT id FROM holds`)}

			th.fake.Interrupt("create", when, api.kill)
			_, err = post(url+"/api/holds/"+h.ID.String()+"/checkout", "")
			require.Error(t, err, "the api should be dead")
			require.Equal(t, "paying none creating", th.state(h))

			_, url = th.startAPI()
			res, err = post(url+"/api/holds/"+h.ID.String()+"/checkout", "")
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, res.StatusCode)
			require.Equal(t, "true", res.Header.Get("Idempotency-Replayed"))
			require.Len(t, th.fake.Intents(), 1, "a second PaymentIntent was created")
			p := purchase{h: h, ref: th.ref(h)}
			require.NoError(t, th.fake.Pay(p.ref))
			th.startProcess("worker")
			th.requireSoldOnce(p)
		})
	}
}

func (th *theatre) startAPI() (api *process, url string) {
	th.t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(th.t, err)
	addr := ln.Addr().String()
	require.NoError(th.t, ln.Close()) // the api takes the port that was free
	api = th.startProcess("api", "HTTP_ADDR="+addr)
	url = "http://" + addr
	eventuallyTrue(th.t, "the api answers", func() bool {
		res, err := http.Get(url + "/healthz")
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == http.StatusOK
	})
	return api, url
}

// The worker dies while it hands an email to the mail server.
func TestCrashWhileSendingAnEmail(t *testing.T) {
	th := newTheatre(t, 0)
	silent, err := net.Listen("tcp", "127.0.0.1:0") // takes the call and never answers
	require.NoError(t, err)
	defer silent.Close()
	address := uuid.New().String() + "@example.com"
	require.NoError(t, auth.NewService(th.pool, []byte("a key that only the crash tests use")).RequestCode(t.Context(), uuid.New(), address))

	worker := th.startProcess("worker", "SMTP_ADDR="+silent.Addr().String())
	conn, err := silent.Accept()
	require.NoError(t, err)
	worker.kill()
	conn.Close()
	require.Equal(t, 1, testdb.QueryOne[int](t, th.pool, `SELECT count(*) FROM emails`))

	testdb.Exec(t, th.pool, `UPDATE emails SET next_attempt_at = now()`) // saves the 30 seconds of the lease
	th.startProcess("worker", "SMTP_ADDR="+testdb.MailServer(t))
	eventuallyTrue(t, "the email arrives", func() bool { return len(testdb.MailTo(t, address)) == 1 })
	eventuallyTrue(t, "it is forgotten", func() bool { return testdb.QueryOne[int](t, th.pool, `SELECT count(*) FROM emails`) == 0 })
}

// Not at a chosen step this time, but anywhere, again and again.
func TestCrashAtRandom(t *testing.T) {
	th := newTheatre(t, 0.5)
	purchases := make([]purchase, 60)
	for i := range purchases {
		purchases[i] = th.checkout()
	}
	paid := make(chan struct{})
	go func() {
		defer close(paid)
		for _, p := range purchases {
			assert.NoError(t, th.fake.Pay(p.ref))
			time.Sleep(50 * time.Millisecond)
		}
	}()
	kills := 0
	for done := false; !done; kills++ {
		th.skipLeases()
		worker := th.startProcess("worker")
		time.Sleep(100*time.Millisecond + rand.N(400*time.Millisecond)) // it needs a moment to start
		worker.kill()
		select {
		case <-paid:
			done = true
		default:
		}
	}
	finished := testdb.QueryOne[int](t, th.pool, `SELECT count(*) FROM payments WHERE status = 'captured'`)
	t.Logf("killed the worker %d times, %d of %d payments were finished by then", kills, finished, len(purchases))
	th.skipLeases()
	th.startProcess("worker")
	th.requireSoldOnce(purchases...)
}
