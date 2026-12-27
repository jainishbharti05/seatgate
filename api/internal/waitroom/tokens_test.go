package waitroom_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

const testKey = "a key that only the waiting room tests use"

func TestAdmissionTokenIsForOneUserAndEvent(t *testing.T) {
	tokens := waitroom.NewTokens([]byte(testKey))
	event, user := uuid.New(), uuid.New()
	token, err := tokens.NewAdmission(event, user, time.Now().Add(time.Minute))
	require.NoError(t, err)

	require.NoError(t, tokens.CheckAdmission(token, event, user))
	require.ErrorIs(t, tokens.CheckAdmission(token, event, uuid.New()), waitroom.ErrAdmissionInvalid)
	require.ErrorIs(t, tokens.CheckAdmission(token, uuid.New(), user), waitroom.ErrAdmissionInvalid)
	require.ErrorIs(t, tokens.CheckAdmission("", event, user), waitroom.ErrAdmissionRequired)
	require.ErrorIs(t, tokens.CheckAdmission("not a token", event, user), waitroom.ErrAdmissionInvalid)
}

func TestAdmissionTokenExpiresWithFiveSecondsOfGrace(t *testing.T) {
	tokens := waitroom.NewTokens([]byte(testKey))
	event, user := uuid.New(), uuid.New()
	justOver, err := tokens.NewAdmission(event, user, time.Now().Add(-2*time.Second))
	require.NoError(t, err)
	require.NoError(t, tokens.CheckAdmission(justOver, event, user))
	over, err := tokens.NewAdmission(event, user, time.Now().Add(-10*time.Second))
	require.NoError(t, err)
	require.ErrorIs(t, tokens.CheckAdmission(over, event, user), waitroom.ErrAdmissionExpired)
}

func TestForgedAdmissionTokensAreRefused(t *testing.T) {
	tokens := waitroom.NewTokens([]byte(testKey))
	event, user := uuid.New(), uuid.New()
	good, err := tokens.NewAdmission(event, user, time.Now().Add(time.Minute))
	require.NoError(t, err)
	parsed, _, err := jwt.NewParser().ParseUnverified(good, jwt.MapClaims{})
	require.NoError(t, err)

	// sign makes a token like the good one, except for one change.
	sign := func(method jwt.SigningMethod, key any, change func(jwt.MapClaims)) string {
		claims := jwt.MapClaims{}
		for name, value := range parsed.Claims.(jwt.MapClaims) {
			claims[name] = value
		}
		change(claims)
		token := jwt.NewWithClaims(method, claims)
		token.Header["kid"] = parsed.Header["kid"]
		signed, err := token.SignedString(key)
		require.NoError(t, err)
		return signed
	}
	same := func(jwt.MapClaims) {}
	require.NoError(t, tokens.CheckAdmission(sign(jwt.SigningMethodHS256, []byte(testKey), same), event, user),
		"without a change it must pass, or the cases below prove nothing")

	parts := strings.Split(good, ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	altered := base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(payload), user.String(), uuid.New().String(), 1)))

	for name, token := range map[string]string{
		"altered":         parts[0] + "." + altered + "." + parts[2],
		"another key":     sign(jwt.SigningMethodHS256, []byte("another key, just as long as the real one"), same),
		"no signature":    sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, same),
		"other algorithm": sign(jwt.SigningMethodHS512, []byte(testKey), same),
		"other issuer":    sign(jwt.SigningMethodHS256, []byte(testKey), func(c jwt.MapClaims) { c["iss"] = "someone" }),
		"other audience":  sign(jwt.SigningMethodHS256, []byte(testKey), func(c jwt.MapClaims) { c["aud"] = "seatgate-queue" }),
		"no expiry":       sign(jwt.SigningMethodHS256, []byte(testKey), func(c jwt.MapClaims) { delete(c, "exp") }),
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, tokens.CheckAdmission(token, event, user), waitroom.ErrAdmissionInvalid)
		})
	}
}
