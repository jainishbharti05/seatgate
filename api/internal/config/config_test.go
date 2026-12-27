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
		DatabaseURL: "postgres://x", HTTPAddr: ":8080", LogLevel: slog.LevelInfo,
	}, cfg)
}

func TestLoadReadsEveryVariable(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"DATABASE_URL": "postgres://x", "HTTP_ADDR": ":9000", "LOG_LEVEL": "debug",
	}))
	require.NoError(t, err)
	require.Equal(t, config.Config{
		DatabaseURL: "postgres://x", HTTPAddr: ":9000", LogLevel: slog.LevelDebug,
	}, cfg)
}

func TestLoadReportsAllProblemsAtOnce(t *testing.T) {
	_, err := config.Load(env(map[string]string{"LOG_LEVEL": "loud"}))
	require.ErrorContains(t, err, "DATABASE_URL")
	require.ErrorContains(t, err, "LOG_LEVEL")
}
