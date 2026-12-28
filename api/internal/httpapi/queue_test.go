package httpapi_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// queueing returns a signed-in client of an api that has a waiting room.
func queueing(t *testing.T, pool *pgxpool.Pool, rdb *redis.Client) *client {
	logger := slog.New(slog.DiscardHandler)
	c := &client{t: t, cookies: map[string]string{}, api: httpapi.New(httpapi.Deps{
		Logger: logger, Holds: hold.NewService(pool), Auth: auth.NewService(pool, []byte("a key that only this test file uses")), SkipSignInCode: true,
		Queue: waitroom.NewRoom(rdb, pool, tokens, logger), Admissions: tokens,
	})}
	require.Equal(t, http.StatusOK, c.do("POST", "/api/session", `{"email":"`+uuid.New().String()+`@example.com"}`).Code)
	return c
}

func TestFromTheQueueToAHold(t *testing.T) {
	pool, rdb := testdb.OwnPool(t), testdb.Redis(t)
	eventID, seats := newEvent(t, pool)
	testdb.Exec(t, pool, `UPDATE events SET admit_per_minute = 60`)
	path := "/api/events/" + eventID.String()
	first, second := queueing(t, pool, rdb), queueing(t, pool, rdb)

	requireError(t, second.do("GET", path+"/queue", ""), http.StatusNotFound, "not_queued")
	res := first.do("POST", path+"/queue", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
	admitted := decode[waitroom.Status](t, res)
	require.Equal(t, "admitted", admitted.Status)

	waiting := decode[waitroom.Status](t, second.do("POST", path+"/queue", ""))
	require.Equal(t, "waiting", waiting.Status)
	require.Equal(t, 1, waiting.Position)
	res = second.do("GET", path+"/queue", "", "X-Queue-Ticket: "+waiting.Ticket)
	require.Equal(t, 1, decode[waitroom.Status](t, res).Position)

	holdSeats := func(c *client, token string) int {
		return c.do("POST", path+"/holds", seatsBody(seats...), "Idempotency-Key: some-key-1", "X-Admission-Token: "+token).Code
	}
	require.Equal(t, http.StatusForbidden, holdSeats(second, admitted.AdmissionToken), "a token is for one person")
	require.Equal(t, http.StatusForbidden, holdSeats(second, waiting.Ticket))
	require.Equal(t, http.StatusCreated, holdSeats(first, admitted.AdmissionToken))

	require.Equal(t, http.StatusNoContent, second.do("DELETE", path+"/queue", "").Code)
	require.Equal(t, http.StatusNoContent, second.do("DELETE", path+"/queue", "").Code)
	requireError(t, second.do("GET", path+"/queue", ""), http.StatusNotFound, "not_queued")
}

func TestQueueRefusals(t *testing.T) {
	pool, rdb := testdb.OwnPool(t), testdb.Redis(t)
	eventID, _ := newEvent(t, pool)
	path := "/api/events/" + eventID.String() + "/queue"
	c := queueing(t, pool, rdb)
	requireError(t, c.do("POST", "/api/events/"+uuid.New().String()+"/queue", ""), http.StatusNotFound, "not_found")
	for _, method := range []string{"POST", "GET", "DELETE"} {
		requireError(t, newClient(t, pool).do(method, path, ""), http.StatusUnauthorized, "unauthenticated")
	}

	testdb.Exec(t, pool, `UPDATE events SET lobby_opens_at = now() + interval '1 hour', sale_starts_at = now() + interval '1 hour'`)
	requireError(t, queueing(t, pool, rdb).do("POST", path, ""), http.StatusConflict, "lobby_not_open")
	testdb.Exec(t, pool, `UPDATE events SET lobby_opens_at = now() - interval '2 hours', sale_starts_at = now() - interval '2 hours', starts_at = now() - interval '1 hour'`)
	requireError(t, queueing(t, pool, rdb).do("POST", path, ""), http.StatusConflict, "sale_ended")
}

func TestHoldNeedsAnAdmission(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	c := signedIn(t, pool)
	user := decode[auth.User](t, c.do("GET", "/api/session", ""))
	expired, err := tokens.NewAdmission(eventID, user.ID, time.Now().Add(-time.Minute))
	require.NoError(t, err)
	otherEvent := c.admission(uuid.New())
	for token, code := range map[string]string{"": "admission_required", expired: "admission_expired", otherEvent: "admission_invalid"} {
		res := c.do("POST", "/api/events/"+eventID.String()+"/holds", seatsBody(seats[0]), "Idempotency-Key: some-key-1", "X-Admission-Token: "+token)
		requireError(t, res, http.StatusForbidden, code)
	}
}

func TestWithoutRedisAdmittedPeopleKeepBuying(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	rdb, err := waitroom.Connect("redis://127.0.0.1:1")
	require.NoError(t, err)
	defer rdb.Close()
	c := queueing(t, pool, rdb)
	for _, method := range []string{"POST", "GET", "DELETE"} {
		res := c.do(method, "/api/events/"+eventID.String()+"/queue", "")
		requireError(t, res, http.StatusServiceUnavailable, "unavailable")
		require.NotEmpty(t, res.Header().Get("Retry-After"))
	}
	require.Equal(t, http.StatusCreated, c.createHold(eventID, "some-key-1", seatsBody(seats[0])).Code)
}

func TestReadyz(t *testing.T) {
	up := func(context.Context) error { return nil }
	down := func(context.Context) error { return errors.New("no answer") }
	hangs := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	for _, test := range []struct {
		postgres, redis func(context.Context) error
		status          int
		body            string
	}{
		{up, up, 200, `{"postgres":"ok","redis":"ok"}`},
		{up, down, 200, `{"postgres":"ok","redis":"down"}`},
		{down, up, 503, `{"postgres":"down","redis":"ok"}`},
		{hangs, hangs, 503, `{"postgres":"down","redis":"down"}`},
	} {
		api := httpapi.New(httpapi.Deps{Logger: slog.New(slog.DiscardHandler), PingPostgres: test.postgres, PingRedis: test.redis})
		req, res := get(t, api, "/readyz")
		require.Equal(t, test.status, res.Code)
		require.JSONEq(t, test.body, res.Body.String())
		requireMatchesOpenAPI(t, req, res)
	}
}
