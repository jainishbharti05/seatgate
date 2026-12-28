package httpapi_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// tokens lets tests that aren't about the waiting room skip it.
var tokens = waitroom.NewTokens([]byte("another key that only this package uses"))

// client is a browser with its own cookies.
type client struct {
	t       *testing.T
	api     http.Handler
	cookies map[string]string
}

func newClient(t *testing.T, pool *pgxpool.Pool) *client {
	return &client{t: t, cookies: map[string]string{}, api: httpapi.New(httpapi.Deps{
		Logger:        slog.New(slog.DiscardHandler),
		Events:        event.NewService(pool),
		Holds:         hold.NewService(pool),
		Payments:      payment.NewService(pool, payment.NewStripe("sk_test_unused", "http://127.0.0.1:1"), slog.New(slog.DiscardHandler)),
		Auth:          auth.NewService(pool, []byte("a key that only this test file uses")),
		Admissions:    tokens,
		SecureCookies: true,
	})}
}

func signedIn(t *testing.T, pool *pgxpool.Pool) *client {
	c := newClient(t, pool)
	res := c.do("POST", "/api/session", `{"email":"`+uuid.New().String()+`@example.com"}`)
	require.Equal(t, http.StatusOK, res.Code)
	return c
}

// do sends a request with optional "Name: value" headers. It checks every
// response against docs/openapi.yaml.
func (c *client) do(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
	for _, h := range headers {
		name, value, _ := strings.Cut(h, ": ")
		req.Header.Set(name, value)
	}
	for name, value := range c.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	res := httptest.NewRecorder()
	c.api.ServeHTTP(res, req)
	for _, cookie := range res.Result().Cookies() {
		if cookie.MaxAge < 0 {
			delete(c.cookies, cookie.Name)
		} else {
			c.cookies[cookie.Name] = cookie.Value
		}
	}
	requireMatchesOpenAPI(c.t, req, res)
	return res
}

func (c *client) createHold(eventID uuid.UUID, key, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do("POST", "/api/events/"+eventID.String()+"/holds", body,
		"Idempotency-Key: "+key, "X-Admission-Token: "+c.admission(eventID))
}

// admission is a token as the waiting room would give it to this user.
func (c *client) admission(eventID uuid.UUID) string {
	c.t.Helper()
	res := c.do("GET", "/api/session", "")
	if res.Code != http.StatusOK {
		return ""
	}
	token, err := tokens.NewAdmission(eventID, decode[auth.User](c.t, res).ID, time.Now().Add(time.Minute))
	require.NoError(c.t, err)
	return token
}

// newEvent creates an event with two seats.
func newEvent(t *testing.T, pool *pgxpool.Pool) (uuid.UUID, []int64) {
	t.Helper()
	titleID, venueID := testdb.NewTitleAndVenue(t, pool)
	var eventID uuid.UUID
	var seats []int64
	require.NoError(t, pool.QueryRow(t.Context(), `
		INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
		VALUES ($1, $2, now() + interval '1 day', now(), now(), 100) RETURNING id`, titleID, venueID).Scan(&eventID))
	require.NoError(t, pool.QueryRow(t.Context(), `
		WITH section AS (
			INSERT INTO sections (event_id, name, price_cents, position)
			VALUES ($1, 'Floor', 5000, 1) RETURNING id, event_id
		), new_seats AS (
			INSERT INTO seats (event_id, section_id, row_label, seat_number)
			SELECT event_id, id, 'A', n FROM section, generate_series(1, 2) n RETURNING id
		)
		SELECT array_agg(id ORDER BY id) FROM new_seats`, eventID).Scan(&seats))
	return eventID, seats
}

func seatsBody(ids ...int64) string {
	b, _ := json.Marshal(map[string]any{"seat_ids": ids})
	return string(b)
}

func decode[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &v))
	return v
}

func TestSessionFromSignInToSignOut(t *testing.T) {
	c := newClient(t, testdb.Pool(t))
	requireError(t, c.do("GET", "/api/session", ""), http.StatusUnauthorized, "unauthenticated")

	res := c.do("POST", "/api/session", `{"email":"Visitor@Example.com"}`)
	require.Equal(t, http.StatusOK, res.Code)
	user := decode[auth.User](t, res)
	require.Equal(t, "visitor@example.com", user.Email)
	cookie := res.Result().Cookies()[0]
	require.Equal(t, "sg_session", cookie.Name)
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	require.Equal(t, "/", cookie.Path)
	require.Equal(t, 24*60*60, cookie.MaxAge)

	require.Equal(t, user, decode[auth.User](t, c.do("GET", "/api/session", "")))
	require.Equal(t, http.StatusNoContent, c.do("DELETE", "/api/session", "").Code)
	require.Empty(t, c.cookies)
	requireError(t, c.do("DELETE", "/api/session", ""), http.StatusUnauthorized, "unauthenticated")
}

func TestSignInRefusesBadInput(t *testing.T) {
	c := newClient(t, testdb.Pool(t))
	for _, body := range []string{"", "{", `{}`, `{"email":"nobody"}`, `{"email":5}`, `[]`,
		`{"email":"a@example.com"} extra`, `{"email":"` + strings.Repeat("a", 70_000) + `"}`} {
		requireError(t, c.do("POST", "/api/session", body), http.StatusBadRequest, "invalid_request")
	}
}

func TestEventEndpoints(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := newEvent(t, pool)
	c := newClient(t, pool)

	res := c.do("GET", "/api/events/"+eventID.String(), "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, eventID, decode[event.Event](t, res).ID)
	res = c.do("GET", "/api/events", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), eventID.String())
	requireError(t, c.do("GET", "/api/events/"+uuid.New().String(), ""), http.StatusNotFound, "not_found")
}

func TestHoldFromCreateToRelease(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	owner, other := signedIn(t, pool), signedIn(t, pool)

	res := owner.createHold(eventID, "first-click", seatsBody(seats...))
	require.Equal(t, http.StatusCreated, res.Code)
	require.Empty(t, res.Header().Get("Idempotency-Replayed"))
	h := decode[hold.Hold](t, res)
	require.EqualValues(t, 10000, h.TotalCents)

	again := owner.createHold(eventID, "first-click", seatsBody(seats...))
	require.Equal(t, http.StatusCreated, again.Code)
	require.Equal(t, "true", again.Header().Get("Idempotency-Replayed"))
	require.Equal(t, res.Body.String(), again.Body.String())

	// The day 3 check: a seat held in one browser is refused in the other.
	requireError(t, other.createHold(eventID, "other-click", seatsBody(seats[0])), http.StatusConflict, "seats_unavailable")

	path := "/api/holds/" + h.ID.String()
	require.Equal(t, h, decode[hold.Hold](t, owner.do("GET", path, "")))
	requireError(t, other.do("GET", path, ""), http.StatusNotFound, "not_found")
	requireError(t, other.do("DELETE", path, ""), http.StatusNotFound, "not_found")

	require.Equal(t, http.StatusNoContent, owner.do("DELETE", path, "").Code)
	require.Equal(t, http.StatusNoContent, owner.do("DELETE", path, "").Code)
	require.Equal(t, "released", decode[hold.Hold](t, owner.do("GET", path, "")).Status)
	require.Equal(t, http.StatusCreated, other.createHold(eventID, "third-click", seatsBody(seats[0])).Code)
}

func TestHoldRefusals(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	c := signedIn(t, pool)
	path := "/api/events/" + eventID.String() + "/holds"

	requireError(t, newClient(t, pool).createHold(eventID, "some-key-1", seatsBody(seats[0])), http.StatusUnauthorized, "unauthenticated")
	requireError(t, c.do("POST", path, seatsBody(seats[0]), "X-Admission-Token: "+c.admission(eventID)), http.StatusBadRequest, "invalid_request") // no key
	requireError(t, c.createHold(eventID, "short", seatsBody(seats[0])), http.StatusBadRequest, "invalid_request")
	requireError(t, c.createHold(eventID, strings.Repeat("k", 256), seatsBody(seats[0])), http.StatusBadRequest, "invalid_request")
	requireError(t, c.createHold(eventID, "some-key-1", `{"seat_ids":"1"}`), http.StatusBadRequest, "invalid_request")
	requireError(t, c.createHold(eventID, "some-key-1", seatsBody()), http.StatusBadRequest, "invalid_request")
	requireError(t, c.createHold(eventID, "some-key-1", seatsBody(seats[0], seats[0])), http.StatusBadRequest, "invalid_request")
	requireError(t, c.createHold(eventID, "some-key-1", seatsBody(1, 2, 3, 4, 5, 6, 7)), http.StatusUnprocessableEntity, "too_many_seats")
	requireError(t, c.createHold(eventID, "some-key-1", seatsBody(1<<60)), http.StatusUnprocessableEntity, "unknown_seat")
	requireError(t, c.createHold(uuid.New(), "some-key-1", seatsBody(seats[0])), http.StatusNotFound, "not_found")

	// None of the refusals above kept the key.
	res := c.createHold(eventID, "some-key-1", seatsBody(seats[0]))
	require.Equal(t, http.StatusCreated, res.Code)
	requireError(t, c.createHold(eventID, "some-key-1", seatsBody(seats[1])), http.StatusUnprocessableEntity, "idempotency_key_reused")

	res2 := c.createHold(eventID, "some-key-2", seatsBody(seats[1]))
	requireError(t, res2, http.StatusConflict, "hold_exists")
	body := decode[struct {
		Error struct {
			Details struct {
				HoldID uuid.UUID `json:"hold_id"`
			} `json:"details"`
		} `json:"error"`
	}](t, res2)
	require.Equal(t, decode[hold.Hold](t, res).ID, body.Error.Details.HoldID)
}

func TestSessionOfADeletedUserIsSignedOut(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	c := signedIn(t, pool)
	user := decode[auth.User](t, c.do("GET", "/api/session", ""))
	admission := c.admission(eventID)
	_, err := pool.Exec(t.Context(), `DELETE FROM users WHERE id = $1`, user.ID)
	require.NoError(t, err)

	requireError(t, c.do("GET", "/api/session", ""), http.StatusUnauthorized, "unauthenticated")
	res := c.do("POST", "/api/events/"+eventID.String()+"/holds", seatsBody(seats[0]), "Idempotency-Key: some-key-1", "X-Admission-Token: "+admission)
	requireError(t, res, http.StatusUnauthorized, "unauthenticated")
}

func TestOtherWebsitesCannotSendRequests(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool)
	c := signedIn(t, pool)
	res := c.do("POST", "/api/events/"+eventID.String()+"/holds", seatsBody(seats[0]),
		"Idempotency-Key: some-key-1", "Sec-Fetch-Site: cross-site", "Origin: https://evil.example")
	requireError(t, res, http.StatusForbidden, "cross_origin")
}
