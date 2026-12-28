package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ErrWrongPassword doesn't say whether the name or the password was wrong.
var ErrWrongPassword = errors.New("wrong username or password")

const (
	AdminSessionLifetime = 12 * time.Hour

	expiryLength = 8
)

// Admin signs in the one person who manages events. Their name and the bcrypt
// hash of their password come from the configuration.
type Admin struct {
	username     string
	passwordHash []byte
	key          []byte
}

// NewAdmin signs sessions with key, like NewService. Without a password hash
// nobody can sign in.
func NewAdmin(username string, passwordHash, key []byte) *Admin {
	return &Admin{username: username, passwordHash: passwordHash, key: key}
}

// SignIn returns a new session, or ErrWrongPassword. It is slow on purpose,
// because bcrypt is, so callers should limit how often it runs.
func (a *Admin) SignIn(username, password string) (string, error) {
	// Both are always checked, so the time doesn't tell which one was wrong.
	rightName := subtle.ConstantTimeCompare([]byte(username), []byte(a.username)) == 1
	rightPassword := bcrypt.CompareHashAndPassword(a.passwordHash, []byte(password)) == nil
	if !rightName || !rightPassword {
		return "", ErrWrongPassword
	}
	expiry := binary.BigEndian.AppendUint64(nil, uint64(time.Now().Add(AdminSessionLifetime).Unix()))
	return base64.RawURLEncoding.EncodeToString(append(expiry, a.sign(expiry)...)), nil
}

// VerifySession returns ErrNoSession unless SignIn made this session and it
// has not ended.
func (a *Admin) VerifySession(session string) error {
	raw, err := base64.RawURLEncoding.DecodeString(session)
	if err != nil || len(raw) != expiryLength+sha256.Size {
		return ErrNoSession
	}
	expiry, signature := raw[:expiryLength], raw[expiryLength:]
	if !hmac.Equal(signature, a.sign(expiry)) || time.Now().Unix() >= int64(binary.BigEndian.Uint64(expiry)) {
		return ErrNoSession
	}
	return nil
}

func (a *Admin) sign(expiry []byte) []byte {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte("admin session\x00")) // so a shopper's session can't pass as this
	mac.Write(expiry)
	mac.Write(a.passwordHash) // so a new password ends all sessions
	return mac.Sum(nil)
}
