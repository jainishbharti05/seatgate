package waitroom

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrAdmissionRequired = errors.New("no admission token")
	ErrAdmissionExpired  = errors.New("admission token has expired")
	ErrAdmissionInvalid  = errors.New("admission token is not valid here")
)

const (
	issuer            = "seatgate"
	admissionAudience = "seatgate-booking"
	ticketAudience    = "seatgate-queue"
	// clockLeeway allows for instances whose clocks differ a little.
	clockLeeway = 5 * time.Second

	// lobbyScores is the number of places in the lobby. Later people are scored
	// by the time in milliseconds, which is always larger.
	lobbyScores = 1_000_000_000
)

// Tokens signs and checks the two tokens of the waiting room. The admission
// token is the permission to hold seats, and any api instance can check it
// without asking Redis. The queue ticket proves a place in the queue.
type Tokens struct {
	key   []byte
	keyID string
}

// NewTokens signs with key. Every api instance needs the same one.
func NewTokens(key []byte) *Tokens {
	sum := sha256.Sum256(append([]byte("key id\x00"), key...))
	return &Tokens{key: key, keyID: hex.EncodeToString(sum[:4])}
}

// claims is the content of both tokens. Embedding RegisteredClaims adds the
// standard fields, such as sub and exp.
type claims struct {
	EventID uuid.UUID `json:"eid"`
	// Only in tickets. The score stays the text that Redis gave us, so it
	// can't change on the way through a float.
	Epoch string `json:"epoch,omitempty"`
	Score string `json:"score,omitempty"`
	jwt.RegisteredClaims
}

// NewAdmission lets one user hold seats for one event until it expires.
func (t *Tokens) NewAdmission(eventID, userID uuid.UUID, expires time.Time) (string, error) {
	return t.sign(admissionAudience, userID, expires, claims{EventID: eventID})
}

// CheckAdmission returns nil if the token lets this user hold seats for this
// event, and otherwise one of the ErrAdmission errors.
func (t *Tokens) CheckAdmission(token string, eventID, userID uuid.UUID) error {
	if token == "" {
		return ErrAdmissionRequired
	}
	_, err := t.parse(token, admissionAudience, eventID, userID)
	if errors.Is(err, jwt.ErrTokenExpired) {
		return ErrAdmissionExpired
	}
	if err != nil {
		return ErrAdmissionInvalid
	}
	return nil
}

func (t *Tokens) newTicket(eventID, userID uuid.UUID, expires time.Time, epoch, score string) (string, error) {
	return t.sign(ticketAudience, userID, expires, claims{EventID: eventID, Epoch: epoch, Score: score})
}

// parseTicket returns empty strings for a ticket that isn't valid. The user is
// then treated like someone who has none.
func (t *Tokens) parseTicket(ticket string, eventID, userID uuid.UUID) (epoch, score string) {
	c, err := t.parse(ticket, ticketAudience, eventID, userID)
	if err != nil {
		return "", ""
	}
	return c.Epoch, c.Score
}

// lobbyScore is the user's place in the lobby. It looks random to anyone
// without the key, but it is always the same for one user and event. With a new
// random number each time, someone could leave and join until they are first.
func (t *Tokens) lobbyScore(eventID, userID uuid.UUID) uint64 {
	mac := hmac.New(sha256.New, t.key)
	mac.Write([]byte("lobby\x00"))
	mac.Write(eventID[:])
	mac.Write(userID[:])
	return binary.BigEndian.Uint64(mac.Sum(nil)) % lobbyScores
}

func (t *Tokens) sign(audience string, userID uuid.UUID, expires time.Time, c claims) (string, error) {
	c.RegisteredClaims = jwt.RegisteredClaims{
		Issuer:    issuer,
		Audience:  jwt.ClaimStrings{audience},
		Subject:   userID.String(),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(expires),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	token.Header["kid"] = t.keyID
	return token.SignedString(t.key)
}

func (t *Tokens) parse(token, audience string, eventID, userID uuid.UUID) (claims, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c,
		func(token *jwt.Token) (any, error) {
			if token.Header["kid"] != t.keyID {
				return nil, errors.New("unknown key")
			}
			return t.key, nil
		},
		// Without this, a token could choose how it is checked.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(audience),
		jwt.WithSubject(userID.String()),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(clockLeeway))
	if err != nil {
		return claims{}, err
	}
	if c.EventID != eventID {
		return claims{}, errors.New("token is for another event")
	}
	return c, nil
}
