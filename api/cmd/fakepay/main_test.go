package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
)

func TestLoad(t *testing.T) {
	env := map[string]string{"WEBHOOK_URL": "http://api/webhooks/stripe", "MAX_DELAY": "800ms", "DROP_RATE": "0.02"}
	cfg, err := load(func(name string) string { return env[name] })
	require.NoError(t, err)
	require.Equal(t, fakepay.Config{WebhookURL: "http://api/webhooks/stripe", MaxDelay: 800 * time.Millisecond, DropRate: 0.02}, cfg)

	env = map[string]string{"MIN_DELAY": "slow", "DECLINE_RATE": "5"}
	_, err = load(func(name string) string { return env[name] })
	require.ErrorContains(t, err, "MIN_DELAY")
	require.ErrorContains(t, err, "DECLINE_RATE")
}
