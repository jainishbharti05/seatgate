package auth_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
)

const adminPassword = "correct horse"

func hashOf(t *testing.T, password string) []byte {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	return hash
}

func TestAdminSignInNeedsTheRightNameAndPassword(t *testing.T) {
	admin := auth.NewAdmin("admin", hashOf(t, adminPassword), key)
	session, err := admin.SignIn("admin", adminPassword)
	require.NoError(t, err)
	require.NoError(t, admin.VerifySession(session))

	for _, try := range [][2]string{
		{"admin", "wrong"}, {"admin", ""}, {"root", adminPassword}, {"", adminPassword}, {"admin", adminPassword + strings.Repeat("x", 100)},
	} {
		_, err := admin.SignIn(try[0], try[1])
		require.ErrorIs(t, err, auth.ErrWrongPassword, "%q", try)
	}
}

func TestWithoutAPasswordHashNobodyIsAdmin(t *testing.T) {
	admin := auth.NewAdmin("", nil, key)
	_, err := admin.SignIn("", "")
	require.ErrorIs(t, err, auth.ErrWrongPassword)
}

func TestAdminSessionsCannotBeMadeUp(t *testing.T) {
	hash := hashOf(t, adminPassword)
	admin := auth.NewAdmin("admin", hash, key)
	session, err := admin.SignIn("admin", adminPassword)
	require.NoError(t, err)

	altered := []byte(session)
	altered[0] ^= 1
	userSession := auth.NewService(nil, key).NewSession(uuid.New())
	for _, bad := range []string{"", "x", string(altered), session[:len(session)-1], userSession} {
		require.ErrorIs(t, admin.VerifySession(bad), auth.ErrNoSession, "%q", bad)
	}
	_, err = auth.NewService(nil, key).VerifySession(session)
	require.ErrorIs(t, err, auth.ErrNoSession, "an admin session is not a user's")

	otherKey := auth.NewAdmin("admin", hash, []byte("another key"))
	require.ErrorIs(t, otherKey.VerifySession(session), auth.ErrNoSession)
	newPassword := auth.NewAdmin("admin", hashOf(t, "new one"), key)
	require.ErrorIs(t, newPassword.VerifySession(session), auth.ErrNoSession, "a new password ends old sessions")
}

func TestAdminSessionsEnd(t *testing.T) {
	hash := hashOf(t, adminPassword)
	synctest.Test(t, func(t *testing.T) { // time in here is fake
		admin := auth.NewAdmin("admin", hash, key)
		session, err := admin.SignIn("admin", adminPassword)
		require.NoError(t, err)
		time.Sleep(auth.AdminSessionLifetime - time.Second)
		require.NoError(t, admin.VerifySession(session))
		time.Sleep(time.Second)
		require.ErrorIs(t, admin.VerifySession(session), auth.ErrNoSession)
	})
}
