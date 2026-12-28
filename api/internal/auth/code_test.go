package auth_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func newEmail() string { return uuid.New().String() + "@example.com" }

func emailsTo(t *testing.T, pool *pgxpool.Pool, address string) int {
	t.Helper()
	return testdb.QueryOne[int](t, pool, `SELECT count(*) FROM emails WHERE recipient = $1`, address)
}

// ask returns the id and the code of a new request.
func ask(t *testing.T, a *auth.Service, pool *pgxpool.Pool, address string) (uuid.UUID, string) {
	t.Helper()
	id := uuid.New()
	require.NoError(t, a.RequestCode(t.Context(), id, address))
	text := testdb.QueryOne[string](t, pool, `SELECT body_text FROM emails WHERE recipient = $1 ORDER BY created_at DESC LIMIT 1`, strings.ToLower(address))
	code := regexp.MustCompile(`\b\d{6}\b`).FindString(text)
	require.NotEmpty(t, code, text)
	return id, code
}

func otherThan(code string) string {
	if code == "123456" {
		return "654321"
	}
	return "123456"
}

func TestACodeSignsInOnce(t *testing.T) {
	pool := testdb.Pool(t)
	a, address := auth.NewService(pool, key), newEmail()
	id, code := ask(t, a, pool, strings.ToUpper(address))

	user, err := a.SignInWithCode(t.Context(), id, code)
	require.NoError(t, err)
	require.Equal(t, address, user.Email)
	_, err = a.SignInWithCode(t.Context(), id, code)
	require.ErrorIs(t, err, auth.ErrCodeEnded, "used")

	id, code = ask(t, a, pool, address)
	again, err := a.SignInWithCode(t.Context(), id, code)
	require.NoError(t, err)
	require.Equal(t, user, again)
}

func TestAWrongCodeCanBeTriedFiveTimes(t *testing.T) {
	pool := testdb.Pool(t)
	a, address := auth.NewService(pool, key), newEmail()
	id, code := ask(t, a, pool, address)
	for range auth.MaxCodeAttempts - 1 {
		_, err := a.SignInWithCode(t.Context(), id, otherThan(code))
		require.ErrorIs(t, err, auth.ErrWrongCode)
	}
	_, err := a.SignInWithCode(t.Context(), id, otherThan(code))
	require.ErrorIs(t, err, auth.ErrCodeEnded, "that was the last attempt")
	_, err = a.SignInWithCode(t.Context(), id, code)
	require.ErrorIs(t, err, auth.ErrCodeEnded)
	require.Zero(t, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM users WHERE email = $1`, address))
}

func TestTheRightCodeStillWorksAtTheFifthAttempt(t *testing.T) {
	pool := testdb.Pool(t)
	a := auth.NewService(pool, key)
	id, code := ask(t, a, pool, newEmail())
	for range auth.MaxCodeAttempts - 1 {
		_, err := a.SignInWithCode(t.Context(), id, otherThan(code))
		require.ErrorIs(t, err, auth.ErrWrongCode)
	}
	_, err := a.SignInWithCode(t.Context(), id, code)
	require.NoError(t, err)
}

func TestAnOldCodeIsRefused(t *testing.T) {
	pool := testdb.Pool(t)
	a := auth.NewService(pool, key)
	id, code := ask(t, a, pool, newEmail())
	left := testdb.QueryOne[float64](t, pool, `SELECT extract(epoch FROM expires_at - now())::float8 FROM sign_in_codes WHERE id = $1`, id)
	require.InDelta(t, 600, left, 5)
	testdb.Exec(t, pool, `UPDATE sign_in_codes SET expires_at = now() WHERE id = $1`, id)
	_, err := a.SignInWithCode(t.Context(), id, code)
	require.ErrorIs(t, err, auth.ErrCodeEnded)
}

func TestACodeWorksOnlyWithItsOwnRequest(t *testing.T) {
	pool := testdb.Pool(t)
	a := auth.NewService(pool, key)
	_, first := ask(t, a, pool, newEmail())
	other, second := ask(t, a, pool, newEmail())
	if first != second { // one time in a million they are the same
		_, err := a.SignInWithCode(t.Context(), other, first)
		require.ErrorIs(t, err, auth.ErrWrongCode)
	}
	_, err := a.SignInWithCode(t.Context(), uuid.New(), first)
	require.ErrorIs(t, err, auth.ErrCodeEnded)
}

func TestTheCodeItselfIsNotStoredWithTheRequest(t *testing.T) {
	pool := testdb.Pool(t)
	a := auth.NewService(pool, key)
	id, code := ask(t, a, pool, newEmail())
	hash := testdb.QueryOne[[]byte](t, pool, `SELECT code_hash FROM sign_in_codes WHERE id = $1`, id)
	require.Len(t, hash, 32)
	require.NotContains(t, string(hash), code)
	// Six digits can be guessed from a plain hash, so it has to depend on the key.
	_, err := auth.NewService(pool, []byte("some other key of a decent length")).SignInWithCode(t.Context(), id, code)
	require.ErrorIs(t, err, auth.ErrWrongCode)
}

func TestAskingTwiceWithOneIDSendsOneEmail(t *testing.T) {
	pool := testdb.Pool(t)
	a, address := auth.NewService(pool, key), newEmail()
	id, code := ask(t, a, pool, address)
	require.NoError(t, a.RequestCode(t.Context(), id, address))
	require.Equal(t, 1, emailsTo(t, pool, address))
	require.ErrorIs(t, a.RequestCode(t.Context(), id, newEmail()), idempotency.ErrKeyReused)
	_, err := a.SignInWithCode(t.Context(), id, code)
	require.NoError(t, err)
}

func TestFiveCodesAnHourForOneAddress(t *testing.T) {
	pool := testdb.Pool(t)
	a, address := auth.NewService(pool, key), newEmail()
	var sent, refused atomic.Int32
	var requests sync.WaitGroup
	for range 20 {
		requests.Go(func() {
			err := a.RequestCode(context.Background(), uuid.New(), address)
			var tooMany *auth.TooManyCodesError
			switch {
			case err == nil:
				sent.Add(1)
			case errors.As(err, &tooMany) && tooMany.RetryAfter > 59*time.Minute && tooMany.RetryAfter <= time.Hour:
				refused.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	requests.Wait()
	require.EqualValues(t, 5, sent.Load())
	require.EqualValues(t, 15, refused.Load())
	require.Equal(t, 5, emailsTo(t, pool, address))
	require.NoError(t, a.RequestCode(t.Context(), uuid.New(), newEmail()), "others are not affected")

	testdb.Exec(t, pool, `UPDATE sign_in_codes SET created_at = created_at - interval '1 hour' WHERE email = $1`, address)
	require.NoError(t, a.RequestCode(t.Context(), uuid.New(), address))
}

func TestGuessesAtTheSameMomentAreAllCounted(t *testing.T) {
	pool := testdb.Pool(t)
	a := auth.NewService(pool, key)
	id, code := ask(t, a, pool, newEmail())
	try := func(code string) (signedIn, wrong int32) {
		var in, no atomic.Int32
		var guesses sync.WaitGroup
		for range 20 {
			guesses.Go(func() {
				_, err := a.SignInWithCode(context.Background(), id, code)
				switch {
				case err == nil:
					in.Add(1)
				case errors.Is(err, auth.ErrWrongCode):
					no.Add(1)
				case !errors.Is(err, auth.ErrCodeEnded):
					t.Error(err)
				}
			})
		}
		guesses.Wait()
		return in.Load(), no.Load()
	}
	signedIn, wrong := try(otherThan(code))
	require.Zero(t, signedIn)
	require.EqualValues(t, auth.MaxCodeAttempts-1, wrong)
	require.Equal(t, auth.MaxCodeAttempts, testdb.QueryOne[int](t, pool, `SELECT attempts FROM sign_in_codes WHERE id = $1`, id))

	id, code = ask(t, a, pool, newEmail())
	signedIn, _ = try(code)
	require.EqualValues(t, 1, signedIn, "a code works once")
}

func TestNoCodeForWhatIsNotAnEmail(t *testing.T) {
	a := auth.NewService(testdb.Pool(t), key)
	require.ErrorIs(t, a.RequestCode(t.Context(), uuid.New(), "nobody"), auth.ErrInvalidEmail)
}

func TestOldCodesAreDeleted(t *testing.T) {
	pool := testdb.OwnPool(t)
	a := auth.NewService(pool, key)
	old, _ := ask(t, a, pool, newEmail())
	recent, _ := ask(t, a, pool, newEmail())
	testdb.Exec(t, pool, `UPDATE sign_in_codes SET created_at = now() - interval '3 hours' WHERE id = $1`, old)
	deleted, err := auth.DeleteOldCodes(t.Context(), pool)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)
	require.Equal(t, recent, testdb.QueryOne[uuid.UUID](t, pool, `SELECT id FROM sign_in_codes`))
}
