package httpapi_test

import (
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

// newVisitor needs a code to sign in, unlike the clients of the other tests.
func newVisitor(t *testing.T, pool *pgxpool.Pool) *client {
	return &client{t: t, cookies: map[string]string{}, api: httpapi.New(httpapi.Deps{
		Logger: slog.New(slog.DiscardHandler), Auth: auth.NewService(pool, []byte("a key that only this test file uses")), SecureCookies: true,
	})}
}

func codeRequest(id uuid.UUID, email string) string {
	return `{"id":"` + id.String() + `","email":"` + email + `"}`
}

func codeAnswer(id uuid.UUID, code string) string {
	return `{"id":"` + id.String() + `","code":"` + code + `"}`
}

func TestSessionFromTheCodeToSignOut(t *testing.T) {
	pool := testdb.Pool(t)
	c, id := newVisitor(t, pool), uuid.New()
	requireError(t, c.do("GET", "/api/session", ""), http.StatusUnauthorized, "unauthenticated")

	require.Equal(t, http.StatusNoContent, c.do("POST", "/api/session/code", codeRequest(id, "Visitor@Example.com")).Code)
	require.Empty(t, c.cookies)
	code := regexp.MustCompile(`\d{6}`).FindString(testdb.QueryOne[string](t, pool, `SELECT body_text FROM emails WHERE recipient = 'visitor@example.com'`))
	wrong := "000000"
	if code == wrong {
		wrong = "000001"
	}
	requireError(t, c.do("POST", "/api/session", codeAnswer(id, wrong)), http.StatusUnprocessableEntity, "wrong_code")
	require.Empty(t, c.cookies)

	res := c.do("POST", "/api/session", codeAnswer(id, code))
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
	requireError(t, newVisitor(t, pool).do("POST", "/api/session", codeAnswer(id, code)), http.StatusGone, "code_ended")

	require.Equal(t, user, decode[auth.User](t, c.do("GET", "/api/session", "")))
	require.Equal(t, http.StatusNoContent, c.do("DELETE", "/api/session", "").Code)
	require.Empty(t, c.cookies)
	requireError(t, c.do("DELETE", "/api/session", ""), http.StatusUnauthorized, "unauthenticated")
}

func TestSignInRefusesBadInput(t *testing.T) {
	c, id := newVisitor(t, testdb.Pool(t)), uuid.New().String()
	for _, body := range []string{"", "{", `{}`, `[]`, `{"code":"123456"}`, `{"id":"1","code":"123456"}`,
		`{"id":"` + id + `"}`, `{"id":"` + id + `","code":"12345"}`, `{"id":"` + id + `","code":"12345a"}`, `{"id":"` + id + `","code":123456}`,
		`{"id":"` + id + `","code":"123456"} extra`, `{"id":"` + strings.Repeat("a", 70_000) + `"}`} {
		requireError(t, c.do("POST", "/api/session", body), http.StatusBadRequest, "invalid_request")
	}
	for _, body := range []string{"", `{}`, `{"email":"a@example.com"}`, `{"id":"1","email":"a@example.com"}`,
		`{"id":"` + id + `"}`, `{"id":"` + id + `","email":"nobody"}`, `{"id":"` + id + `","email":5}`} {
		requireError(t, c.do("POST", "/api/session/code", body), http.StatusBadRequest, "invalid_request")
	}
}

func TestAnEmailAloneSignsInOnlyWithTheSettingForLoadTests(t *testing.T) {
	pool := testdb.Pool(t)
	visitor := newVisitor(t, pool)
	requireError(t, visitor.do("POST", "/api/session", `{"email":"alone@example.com"}`), http.StatusBadRequest, "invalid_request")
	require.Empty(t, visitor.cookies)
	require.Zero(t, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM users WHERE email = 'alone@example.com'`))
	require.Equal(t, http.StatusOK, newClient(t, pool).do("POST", "/api/session", `{"email":"alone@example.com"}`).Code)
}

func TestTheSixthCodeInAnHourIsRefused(t *testing.T) {
	c := newVisitor(t, testdb.Pool(t))
	for range 5 {
		require.Equal(t, http.StatusNoContent, c.do("POST", "/api/session/code", codeRequest(uuid.New(), "often@example.com")).Code)
	}
	res := c.do("POST", "/api/session/code", codeRequest(uuid.New(), "often@example.com"))
	requireError(t, res, http.StatusTooManyRequests, "too_many_codes")
	seconds, err := strconv.Atoi(res.Header().Get("Retry-After"))
	require.NoError(t, err)
	require.InDelta(t, 3600, seconds, 10)
}
