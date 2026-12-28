// Package auth signs people in with a code that is sent to their email address.
// docs/adr/0016-sign-in-with-an-email-code.md explains what that protects.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

var (
	ErrInvalidEmail = errors.New("not an email address")
	ErrNoSession    = errors.New("not signed in")
)

const (
	SessionLifetime = 24 * time.Hour

	maxEmailLength = 254
	// A session is the user id, the expiry in Unix seconds, and a signature.
	payloadLength = 16 + 8
)

// User is the User schema in docs/openapi.yaml.
type User struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
}

type Service struct {
	pool    *pgxpool.Pool
	queries *store.Queries
	key     []byte
}

// NewService signs sessions and hashes codes with key. Every api instance needs the same one.
func NewService(pool *pgxpool.Pool, key []byte) *Service {
	return &Service{pool: pool, queries: store.New(pool), key: key}
}

// SignInWithoutCode finds the user with this email, or creates one, and believes
// that it is theirs. It is only for load tests and tests.
func (s *Service) SignInWithoutCode(ctx context.Context, email string) (User, error) {
	email, err := normalize(email)
	if err != nil {
		return User{}, err
	}
	user, err := s.queries.SignInUser(ctx, email)
	if err != nil {
		return User{}, fmt.Errorf("sign in: %w", err)
	}
	return User{ID: user.ID, Email: user.Email}, nil
}

// normalize returns the one way in which we write an email address.
func normalize(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	// ParseAddress also accepts forms like "Name <a@example.com>", so the
	// result has to be the same as the input.
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > maxEmailLength {
		return "", ErrInvalidEmail
	}
	return email, nil
}

// User returns ErrNoSession if the user no longer exists.
func (s *Service) User(ctx context.Context, id uuid.UUID) (User, error) {
	user, err := s.queries.UserByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNoSession
	}
	if err != nil {
		return User{}, fmt.Errorf("read user: %w", err)
	}
	return User{ID: user.ID, Email: user.Email}, nil
}

// NewSession returns a cookie value that proves who the user is until it
// expires. Nothing is stored, so any api instance can check it.
func (s *Service) NewSession(userID uuid.UUID) string {
	session := make([]byte, 0, payloadLength+sha256.Size)
	session = append(session, userID[:]...)
	session = binary.BigEndian.AppendUint64(session, uint64(time.Now().Add(SessionLifetime).Unix()))
	return base64.RawURLEncoding.EncodeToString(append(session, s.sign(session)...))
}

// VerifySession returns the user a session belongs to, or ErrNoSession.
func (s *Service) VerifySession(session string) (uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(session)
	if err != nil || len(raw) != payloadLength+sha256.Size {
		return uuid.UUID{}, ErrNoSession
	}
	payload, signature := raw[:payloadLength], raw[payloadLength:]
	// hmac.Equal takes the same time wherever the first difference is, so the
	// time doesn't help anyone to guess a signature.
	if !hmac.Equal(signature, s.sign(payload)) {
		return uuid.UUID{}, ErrNoSession
	}
	if time.Now().Unix() >= int64(binary.BigEndian.Uint64(payload[16:])) {
		return uuid.UUID{}, ErrNoSession
	}
	return uuid.UUID(payload[:16]), nil
}

func (s *Service) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte("session\x00")) // so no other kind of token can pass as a session
	mac.Write(payload)
	return mac.Sum(nil)
}
