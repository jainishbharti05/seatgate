package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"math/big"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/email"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	CodeLifetime    = 10 * time.Minute
	MaxCodeAttempts = 5
	// maxCodesPerHour keeps anyone from filling someone else's mailbox. With the
	// attempts it also limits guessing: 25 tries an hour at a million codes.
	maxCodesPerHour = 5
)

var (
	ErrWrongCode = errors.New("wrong code")
	// ErrCodeEnded doesn't say whether a code was used, too old, tried too often
	// or never existed.
	ErrCodeEnded = errors.New("the code can't be used any more")
)

// TooManyCodesError means that this email address was sent enough codes.
type TooManyCodesError struct{ RetryAfter time.Duration }

func (e *TooManyCodesError) Error() string { return "too many codes for one email address" }

// RequestCode sends a code to an email address. The browser chooses the id and
// needs it again to sign in, so nobody else can use up the attempts. Asking
// twice with one id sends one email.
func (s *Service) RequestCode(ctx context.Context, id uuid.UUID, address string) error {
	address, err := normalize(address)
	if err != nil {
		return err
	}
	// In one transaction, so there is no code without its email.
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := q.LockSignInEmail(ctx, address); err != nil {
			return fmt.Errorf("lock email: %w", err)
		}
		known, err := q.SignInCodeEmail(ctx, id)
		if err == nil {
			return sameEmail(known, address)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("find code: %w", err)
		}
		recent, err := q.RecentSignInCodes(ctx, address)
		if err != nil {
			return fmt.Errorf("count codes: %w", err)
		}
		if recent.Sent >= maxCodesPerHour {
			return &TooManyCodesError{time.Duration(recent.OldestEndsIn * float64(time.Second))}
		}
		code, err := newCode()
		if err != nil {
			return err
		}
		added, err := q.InsertSignInCode(ctx, store.InsertSignInCodeParams{
			ID: id, Email: address, CodeHash: s.hashCode(id, code), ValidSeconds: CodeLifetime.Seconds(),
		})
		if err != nil {
			return fmt.Errorf("store code: %w", err)
		}
		if added == 0 { // taken just now, for another address
			return idempotency.ErrKeyReused
		}
		m, err := codeEmail(address, code)
		if err != nil {
			return err
		}
		return email.Queue(ctx, q, m, CodeLifetime)
	})
}

func sameEmail(known, address string) error {
	if known != address {
		return idempotency.ErrKeyReused
	}
	return nil
}

// SignInWithCode finds or creates the user whose email address got this code.
// Every call counts as an attempt.
func (s *Service) SignInWithCode(ctx context.Context, id uuid.UUID, code string) (User, error) {
	var user User
	var refused error
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		try, err := q.TrySignInCode(ctx, store.TrySignInCodeParams{
			ID: id, CodeHash: s.hashCode(id, code), MaxAttempts: MaxCodeAttempts,
		})
		// A refusal is not returned from here, because that would roll back and
		// forget the attempt.
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			refused = ErrCodeEnded
			return nil
		case err != nil:
			return err
		case !try.Correct && try.Attempts >= MaxCodeAttempts:
			refused = ErrCodeEnded
			return nil
		case !try.Correct:
			refused = ErrWrongCode
			return nil
		}
		found, err := q.SignInUser(ctx, try.Email)
		user = User{ID: found.ID, Email: found.Email}
		return err
	})
	if err != nil {
		return User{}, fmt.Errorf("sign in with code: %w", err)
	}
	return user, refused
}

// DeleteOldCodes forgets codes that stopped working long ago.
func DeleteOldCodes(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	n, err := store.New(pool).DeleteOldSignInCodes(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete old sign-in codes: %w", err)
	}
	return n, nil
}

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("make code: %w", err)
	}
	return fmt.Sprintf("%06d", n), nil
}

// hashCode needs the key, because a plain hash of six digits is guessed in
// less than a second.
func (s *Service) hashCode(id uuid.UUID, code string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte("sign-in code\x00"))
	mac.Write(id[:])
	mac.Write([]byte(code))
	return mac.Sum(nil)
}

//go:embed code_email.html
var codeHTML string

var codeTemplate = template.Must(template.New("code").Parse(codeHTML))

func codeEmail(address, code string) (email.Message, error) {
	var html bytes.Buffer
	minutes := int(CodeLifetime.Minutes())
	if err := codeTemplate.Execute(&html, map[string]any{"Code": code, "Minutes": minutes}); err != nil {
		return email.Message{}, fmt.Errorf("write code email: %w", err)
	}
	return email.Message{
		To:      address,
		Subject: code + " is your SeatGate code",
		Text: fmt.Sprintf(`Your code for signing in to SeatGate is %s

It works once, within %d minutes, and only on the page where you asked for it.

If you didn't ask for a code, ignore this email. Nobody can sign in without it.
`, code, minutes),
		HTML: html.String(),
	}, nil
}
