package httpapi_test

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/gate"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/ratelimit"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

const (
	adminSession = "/api/admin/session"
	rightLogin   = `{"username":"admin","password":"open sesame"}`
	wrongLogin   = `{"username":"admin","password":"wrong"}`
)

func newAdmin(t *testing.T) *auth.Admin {
	hash, err := bcrypt.GenerateFromPassword([]byte("open sesame"), bcrypt.MinCost)
	require.NoError(t, err)
	return auth.NewAdmin("admin", hash, []byte("a key that only this test file uses"))
}

var ticketCodes = ticket.NewCodes([]byte("a ticket key that only this package uses"))

// office returns someone who is not signed in yet, at an api with an admin.
func office(t *testing.T, pool *pgxpool.Pool, rdb *redis.Client) *client {
	logger := slog.New(slog.DiscardHandler)
	return &client{t: t, cookies: map[string]string{}, api: httpapi.New(httpapi.Deps{
		Logger: logger, Events: event.NewService(pool), Admin: newAdmin(t), SecureCookies: true,
		Auth: auth.NewService(pool, []byte("a key that only this test file uses")), SkipSignInCode: true,
		Queue: waitroom.NewRoom(rdb, pool, tokens, logger), Gate: gate.NewService(pool, ticketCodes),
	})}
}

func newEventBody(id uuid.UUID) string {
	start := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	return `{"id":"` + id.String() + `","name":"Opening Night","category":"theatre","venue":"Hall","city":"Pune","starts_at":"` + start + `",
		"sale_starts_at":"` + time.Now().UTC().Format(time.RFC3339) + `","admit_per_minute":0,
		"sections":[{"name":"Stalls","price_cents":12050,"rows":2,"seats_per_row":3}]}`
}

func TestAdminSessionFromSignInToSignOut(t *testing.T) {
	c := office(t, testdb.Pool(t), testdb.Redis(t))
	requireError(t, c.do("GET", adminSession, ""), http.StatusUnauthorized, "unauthenticated")
	res := c.do("POST", adminSession, wrongLogin)
	requireError(t, res, http.StatusUnauthorized, "unauthenticated")
	require.Contains(t, res.Body.String(), "password")
	requireError(t, c.do("POST", adminSession, `{`), http.StatusBadRequest, "invalid_request")

	res = c.do("POST", adminSession, rightLogin)
	require.Equal(t, http.StatusNoContent, res.Code)
	cookie := res.Result().Cookies()[0]
	require.Equal(t, "sg_admin", cookie.Name)
	require.Equal(t, "/api/admin", cookie.Path)
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.Equal(t, http.StatusNoContent, c.do("GET", adminSession, "").Code)

	require.Equal(t, http.StatusNoContent, c.do("DELETE", adminSession, "").Code)
	requireError(t, c.do("GET", adminSession, ""), http.StatusUnauthorized, "unauthenticated")
}

func TestOnlyTheAdminReachesTheAdminEndpoints(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := newEvent(t, pool)
	c := office(t, pool, testdb.Redis(t))
	require.Equal(t, http.StatusOK, c.do("POST", "/api/session", `{"email":"shopper@example.com"}`).Code)
	c.cookies["sg_admin"] = c.cookies["sg_session"] // a shopper's session in the wrong cookie
	one := "/api/admin/events/" + eventID.String()
	for _, request := range [][3]string{
		{"GET", adminSession}, {"DELETE", adminSession},
		{"POST", "/api/admin/events", newEventBody(uuid.New())}, {"PATCH", one, `{"admit_per_minute":1}`}, {"GET", one + "/stats"},
		{"POST", one + "/scans", `{"id":"` + uuid.New().String() + `","code":"0"}`},
	} {
		requireError(t, c.do(request[0], request[1], request[2]), http.StatusUnauthorized, "unauthenticated")
	}
	require.EqualValues(t, 100, decode[event.Event](t, c.do("GET", "/api/events/"+eventID.String(), "")).AdmitPerMinute)
}

func TestAdminSignInHasItsOwnStrictLimit(t *testing.T) {
	c := limited(t, httpapi.Limits{IP: generous, SignIn: generous, AdminSignIn: ratelimit.Limit{PerMinute: 1, Burst: 2}, User: generous})
	requireError(t, c.do("POST", adminSession, wrongLogin), http.StatusUnauthorized, "unauthenticated")
	require.Equal(t, http.StatusNoContent, c.do("POST", adminSession, rightLogin).Code)
	requireTooMany(t, c.do("POST", adminSession, rightLogin), "rate_limited", 60)
	require.Equal(t, http.StatusNoContent, c.do("GET", adminSession, "").Code, "the session still works")
}

type stats struct {
	QueueLength    *int             `json:"queue_length"`
	AdmittedActive *int             `json:"admitted_active"`
	AdmitPerMinute int              `json:"admit_per_minute"`
	Seats          event.SeatCounts `json:"seats"`
	RevenueCents   int64            `json:"revenue_cents"`
	RedisAvailable bool             `json:"redis_available"`
}

func TestAdminCreatesAnEventAndWatchesIt(t *testing.T) {
	pool, rdb := testdb.Pool(t), testdb.Redis(t)
	c := office(t, pool, rdb)
	require.Equal(t, http.StatusNoContent, c.do("POST", adminSession, rightLogin).Code)

	id := uuid.New()
	res := c.do("POST", "/api/admin/events", newEventBody(id))
	require.Equal(t, http.StatusCreated, res.Code)
	require.Equal(t, id, decode[event.Event](t, res).ID)
	res = c.do("POST", "/api/admin/events", newEventBody(id))
	require.Equal(t, http.StatusOK, res.Code, "the same one again")
	require.Equal(t, id, decode[event.Event](t, res).ID)

	res = c.do("POST", "/api/admin/events", strings.Replace(newEventBody(uuid.New()), "12050", "49", 1))
	requireError(t, res, http.StatusBadRequest, "invalid_request")
	require.Contains(t, res.Body.String(), "Stalls", "it says what is wrong")
	for _, body := range []string{"", "{}", strings.Replace(newEventBody(uuid.New()), "12050", "120.5", 1)} {
		requireError(t, c.do("POST", "/api/admin/events", body), http.StatusBadRequest, "invalid_request")
	}

	shopper := queueing(t, pool, rdb)
	require.Equal(t, "waiting", decode[waitroom.Status](t, shopper.do("POST", "/api/events/"+id.String()+"/queue", "")).Status)
	one := "/api/admin/events/" + id.String()
	now := decode[stats](t, c.do("GET", one+"/stats", ""))
	require.Equal(t, stats{
		QueueLength: new(1), AdmittedActive: new(0), Seats: event.SeatCounts{Available: 6}, RedisAvailable: true,
	}, now)

	res = c.do("PATCH", one, `{"admit_per_minute":500}`)
	require.Equal(t, http.StatusOK, res.Code)
	require.EqualValues(t, 500, decode[event.Event](t, res).AdmitPerMinute)
	require.Equal(t, 500, decode[stats](t, c.do("GET", one+"/stats", "")).AdmitPerMinute)
	for _, body := range []string{"{}", `{"admit_per_minute":-1}`, `{"admit_per_minute":100001}`, `{"admit_per_minute":1.5}`, `{"admit_per_minute":99999999999}`} {
		requireError(t, c.do("PATCH", one, body), http.StatusBadRequest, "invalid_request")
	}

	unknown := "/api/admin/events/" + uuid.New().String()
	requireError(t, c.do("GET", unknown+"/stats", ""), http.StatusNotFound, "not_found")
	requireError(t, c.do("PATCH", unknown, `{"admit_per_minute":1}`), http.StatusNotFound, "not_found")
}

func TestStatsWithoutRedisStillShowSales(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := newEvent(t, pool)
	rdb, err := waitroom.Connect("redis://127.0.0.1:1")
	require.NoError(t, err)
	defer rdb.Close()
	c := office(t, pool, rdb)
	require.Equal(t, http.StatusNoContent, c.do("POST", adminSession, rightLogin).Code)
	res := c.do("GET", "/api/admin/events/"+eventID.String()+"/stats", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, stats{AdmitPerMinute: 100, Seats: event.SeatCounts{Available: 2}}, decode[stats](t, res))
}
