package config_test

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/config"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadUsesDefaults(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	require.NoError(t, err)
	require.Equal(t, config.Config{
		DatabaseURL: "postgres://x", HTTPAddr: ":8080", LogLevel: slog.LevelInfo, SecureCookies: true,
	}, cfg)
}

func TestLoadReadsEveryVariable(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"DATABASE_URL": "postgres://x", "HTTP_ADDR": ":9000", "LOG_LEVEL": "debug",
		"SESSION_KEY": "12345678901234567890123456789012", "INSECURE_COOKIES": "true",
	}))
	require.NoError(t, err)
	require.Equal(t, config.Config{
		DatabaseURL: "postgres://x", HTTPAddr: ":9000", LogLevel: slog.LevelDebug,
		SessionKey: []byte("12345678901234567890123456789012"),
	}, cfg)
}

func TestLoadReportsAllProblemsAtOnce(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"LOG_LEVEL": "loud", "SESSION_KEY": "short", "INSECURE_COOKIES": "maybe",
	}))
	require.ErrorContains(t, err, "DATABASE_URL")
	require.ErrorContains(t, err, "SESSION_KEY")
	require.ErrorContains(t, err, "INSECURE_COOKIES")
	require.ErrorContains(t, err, "LOG_LEVEL")
}
