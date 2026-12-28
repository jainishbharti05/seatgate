package auth_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

var key = []byte("a key that only this test file uses")

func TestSignInCreatesAUserOnceAndFindsThemAgain(t *testing.T) {
	a := auth.NewService(testdb.Pool(t), key)

	first, err := a.SignInWithoutCode(t.Context(), "Once@Example.com")
	require.NoError(t, err)
	require.Equal(t, "once@example.com", first.Email)

	again, err := a.SignInWithoutCode(t.Context(), "  once@example.COM ")
	require.NoError(t, err)
	require.Equal(t, first, again)

	found, err := a.User(t.Context(), first.ID)
	require.NoError(t, err)
	require.Equal(t, first, found)
}

func TestSignInRefusesWhatIsNotAnEmail(t *testing.T) {
	a := auth.NewService(testdb.Pool(t), key)
	for _, email := range []string{
		"", "nobody", "a@", "@example.com", "Name <a@example.com>", "a@example.com, b@example.com",
		"a@example.com\r\nX: y", "a\x00@example.com", strings.Repeat("a", 250) + "@example.com",
	} {
		_, err := a.SignInWithoutCode(t.Context(), email)
		require.ErrorIs(t, err, auth.ErrInvalidEmail, "%q", email)
	}
}

func TestUserThatDoesNotExist(t *testing.T) {
	_, err := auth.NewService(testdb.Pool(t), key).User(t.Context(), uuid.New())
	require.ErrorIs(t, err, auth.ErrNoSession)
}

func TestSessionLastsOneDay(t *testing.T) {
	// synctest runs this with a fake clock, so the day passes at once.
	synctest.Test(t, func(t *testing.T) {
		a := auth.NewService(nil, key)
		user := uuid.New()
		session := a.NewSession(user)

		time.Sleep(auth.SessionLifetime - time.Second)
		got, err := a.VerifySession(session)
		require.NoError(t, err)
		require.Equal(t, user, got)

		time.Sleep(time.Second)
		_, err = a.VerifySession(session)
		require.ErrorIs(t, err, auth.ErrNoSession)
	})
}

func TestSessionCannotBeAltered(t *testing.T) {
	a := auth.NewService(nil, key)
	session := a.NewSession(uuid.New())
	otherKey := auth.NewService(nil, []byte("some other key of a decent length"))

	altered := []string{"", ".", "abc", session + "A", session[1:], otherKey.NewSession(uuid.New())}
	for i := range session {
		if i == len(session)-1 {
			break // the last character has bits that the decoder may ignore
		}
		c := "A"
		if session[i] == 'A' {
			c = "B"
		}
		altered = append(altered, session[:i]+c+session[i+1:])
	}
	for _, s := range altered {
		_, err := a.VerifySession(s)
		require.ErrorIs(t, err, auth.ErrNoSession, "%q", s)
	}
}
