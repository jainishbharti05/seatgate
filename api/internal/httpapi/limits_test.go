package httpapi_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/ratelimit"
)

var generous = ratelimit.Limit{PerMinute: 1, Burst: 1000}

// limited returns a visitor of an api with these limits. No Redis is needed,
// because the limits are then kept in memory.
func limited(t *testing.T, limits httpapi.Limits) *client {
	logger := slog.New(slog.DiscardHandler)
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialerRetries: 1})
	t.Cleanup(func() { _ = rdb.Close() })
	return &client{t: t, cookies: map[string]string{}, api: httpapi.New(httpapi.Deps{
		Logger: logger, Auth: accounts{}, SkipSignInCode: true, Admin: newAdmin(t), Events: noSeats, Webhooks: anyWebhook{}, RateLimiter: ratelimit.New(rdb, logger), Limits: limits,
	})}
}

// accounts treats the email as the session, so these tests need no database.
type accounts struct{}

func (accounts) SignInWithoutCode(_ context.Context, email string) (auth.User, error) {
	return auth.User{ID: uuid.MustParse(email), Email: email}, nil
}
func (accounts) RequestCode(context.Context, uuid.UUID, string) error { return nil }
func (accounts) SignInWithCode(context.Context, uuid.UUID, string) (auth.User, error) {
	return auth.User{}, auth.ErrWrongCode
}
func (accounts) User(_ context.Context, id uuid.UUID) (auth.User, error) {
	return auth.User{ID: id, Email: "a@example.com"}, nil
}
func (accounts) NewSession(id uuid.UUID) string                  { return id.String() }
func (accounts) VerifySession(session string) (uuid.UUID, error) { return uuid.Parse(session) }

var noSeats events = func(context.Context) (event.SeatMap, error) {
	return event.SeatMap{EventID: uuid.New(), Sections: []event.Section{}}, nil
}

type anyWebhook struct{}

func (anyWebhook) Receive(context.Context, []byte, string) error { return nil }

const seatMapPath = "/api/events/" + demoEvent + "/seats"

func requireTooMany(t *testing.T, res *httptest.ResponseRecorder, code string, atMostSeconds int) {
	t.Helper()
	requireError(t, res, http.StatusTooManyRequests, code)
	seconds, err := strconv.Atoi(res.Header().Get("Retry-After"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, seconds, 1)
	require.LessOrEqual(t, seconds, atMostSeconds)
}

func TestEachAddressHasItsOwnLimit(t *testing.T) {
	c := limited(t, httpapi.Limits{IP: ratelimit.Limit{PerMinute: 1, Burst: 2}, SignIn: generous, User: generous})
	from := func(forwarded string) *httptest.ResponseRecorder {
		return c.do("GET", seatMapPath, "", "X-Forwarded-For: "+forwarded)
	}
	require.Equal(t, http.StatusOK, from("203.0.113.1").Code)
	require.Equal(t, http.StatusOK, from("203.0.113.1").Code)
	requireTooMany(t, from("203.0.113.1"), "rate_limited", 60)
	// The load balancer adds the last address. A visitor can send the others.
	requireTooMany(t, from("198.51.100.9, 203.0.113.1"), "rate_limited", 60)
	require.Equal(t, http.StatusOK, from("203.0.113.2").Code)

	// One IPv6 customer gets a whole /64 and could use a new address every time.
	require.Equal(t, http.StatusOK, from("2001:db8:1:1::1").Code)
	require.Equal(t, http.StatusOK, from("2001:db8:1:1::2").Code)
	requireTooMany(t, from("2001:db8:1:1::3"), "rate_limited", 60)
	require.Equal(t, http.StatusOK, from("2001:db8:1:2::1").Code)

	// The live seat map counts too. Stripe and the health checks don't.
	requireTooMany(t, c.do("GET", seatMapPath+"/stream", "", "X-Forwarded-For: 203.0.113.1"), "rate_limited", 60)
	for range 5 {
		require.Equal(t, http.StatusOK, c.do("POST", "/webhooks/stripe", "{}", "Stripe-Signature: x").Code)
		_, res := get(t, c.api, "/healthz")
		require.Equal(t, http.StatusOK, res.Code)
	}
}

func TestWithoutALoadBalancerTheConnectionSaysWhoItIs(t *testing.T) {
	c := limited(t, httpapi.Limits{IP: ratelimit.Limit{PerMinute: 1, Burst: 1}, SignIn: generous, User: generous})
	require.Equal(t, http.StatusOK, c.do("GET", seatMapPath, "").Code)
	requireTooMany(t, c.do("GET", seatMapPath, ""), "rate_limited", 60)
}

func TestAnAccountHasOneLimitAcrossAddresses(t *testing.T) {
	c := limited(t, httpapi.Limits{IP: generous, SignIn: generous, User: ratelimit.Limit{PerMinute: 30, Burst: 2}})
	session := func(user uuid.UUID, ip string) *httptest.ResponseRecorder {
		c.cookies = map[string]string{"sg_session": user.String()}
		return c.do("GET", "/api/session", "", "X-Forwarded-For: "+ip)
	}
	fast, other := uuid.New(), uuid.New()
	require.Equal(t, http.StatusOK, session(fast, "203.0.113.1").Code)
	require.Equal(t, http.StatusOK, session(fast, "203.0.113.2").Code)
	requireTooMany(t, session(fast, "203.0.113.3"), "rate_limited", 2)
	require.Equal(t, http.StatusOK, session(other, "203.0.113.3").Code)
}

// Guessing codes and asking for them are counted apart, so that someone who
// signs in properly needs only one of each.
func TestCodesHaveTheSameLimitAsSigningIn(t *testing.T) {
	c := limited(t, httpapi.Limits{IP: generous, SignIn: ratelimit.Limit{PerMinute: 1, Burst: 2}, User: generous})
	id := uuid.New().String()
	for range 2 {
		require.Equal(t, http.StatusNoContent, c.do("POST", "/api/session/code", `{"id":"`+id+`","email":"a@example.com"}`).Code)
	}
	requireTooMany(t, c.do("POST", "/api/session/code", `{"id":"`+id+`","email":"a@example.com"}`), "rate_limited", 60)
	for range 2 {
		requireError(t, c.do("POST", "/api/session", `{"id":"`+id+`","code":"123456"}`), http.StatusUnprocessableEntity, "wrong_code")
	}
	requireTooMany(t, c.do("POST", "/api/session", `{"id":"`+id+`","code":"123456"}`), "rate_limited", 60)
}

func TestSigningInHasAStricterLimit(t *testing.T) {
	c := limited(t, httpapi.Limits{IP: generous, SignIn: ratelimit.Limit{PerMinute: 1, Burst: 2}, User: generous})
	signIn := func() *httptest.ResponseRecorder {
		return c.do("POST", "/api/session", `{"email":"`+uuid.New().String()+`"}`)
	}
	require.Equal(t, http.StatusOK, signIn().Code)
	require.Equal(t, http.StatusOK, signIn().Code)
	requireTooMany(t, signIn(), "rate_limited", 60)
	require.Equal(t, http.StatusOK, c.do("GET", seatMapPath, "").Code)
	require.Equal(t, http.StatusOK, c.do("GET", "/api/session", "").Code)
}

// slow is a database, or a Stripe, that answers when finish is closed.
type slow struct {
	httpapi.Holds
	finish chan struct{}
}

func (s slow) Get(context.Context, uuid.UUID, uuid.UUID) (hold.Hold, error) {
	<-s.finish
	return hold.Hold{}, hold.ErrNotFound
}

func (s slow) Checkout(context.Context, string, uuid.UUID, uuid.UUID) (payment.Checkout, bool, error) {
	<-s.finish
	return payment.Checkout{}, false, hold.ErrNotFound
}

func TestBookingRequestsInProgressAreLimited(t *testing.T) {
	// Time in here is fake. It moves only when every goroutine waits.
	synctest.Test(t, func(t *testing.T) {
		db := slow{finish: make(chan struct{})}
		api := httpapi.New(httpapi.Deps{Logger: slog.New(slog.DiscardHandler), Auth: accounts{}, Holds: db, Payments: db})
		answers := make(chan *httptest.ResponseRecorder, 200)
		send := func(method, path string) {
			req := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(""))
			req.Header.Set("Idempotency-Key", "some-key-1")
			req.AddCookie(&http.Cookie{Name: "sg_session", Value: uuid.New().String()})
			go func() {
				res := httptest.NewRecorder()
				api.ServeHTTP(res, req)
				answers <- res
			}()
			synctest.Wait() // until it is done or stuck
		}
		one := "/api/holds/" + uuid.New().String()

		// 40 run and 40 wait. The next one is refused at once.
		for range 80 {
			send("GET", one)
		}
		require.Empty(t, answers)
		send("GET", one)
		require.Len(t, answers, 1)
		requireTooMany(t, <-answers, "over_capacity", 5)

		// Payments have their own 40, so a slow Stripe doesn't stop holds, or the
		// other way round.
		send("POST", one+"/checkout")
		require.Empty(t, answers)

		// Whoever has waited for a second gives up.
		time.Sleep(1100 * time.Millisecond)
		synctest.Wait()
		require.Len(t, answers, 40)
		for range 40 {
			requireTooMany(t, <-answers, "over_capacity", 5)
		}

		// Someone who waits gets the first free place.
		send("GET", one)
		require.Empty(t, answers)
		close(db.finish)
		synctest.Wait()
		require.Len(t, answers, 42)
		for range 42 {
			requireError(t, <-answers, http.StatusNotFound, "not_found")
		}
	})
}
