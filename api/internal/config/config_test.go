package config_test

import (
	"log/slog"
	"net/mail"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/config"
	"github.com/jainishbharti05/seatgate/api/internal/email"
)

// bcryptHash is what `htpasswd -B` prints for some password.
const bcryptHash = "$2y$04$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234"

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadUsesDefaults(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	require.NoError(t, err)
	require.Equal(t, config.Config{
		DatabaseURL: "postgres://x", HTTPAddr: ":8080", LogLevel: slog.LevelInfo, SecureCookies: true,
		IPLimitPerMinute: 1200, SignInLimitPerMinute: 60, TraceRatio: 1,
		TMDBAPIBase: "https://api.themoviedb.org",
		SMTP:        email.SMTPConfig{From: mail.Address{Name: "SeatGate", Address: "tickets@seatgate.example"}},
	}, cfg)
}

func TestLoadReadsEveryVariable(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"DATABASE_URL": "postgres://x", "HTTP_ADDR": ":9000", "LOG_LEVEL": "debug",
		"SESSION_KEY": "12345678901234567890123456789012", "INSECURE_COOKIES": "true",
		"REDIS_URL": "redis://x", "TOKEN_KEY": "abcdefghijklmnopqrstuvwxyz123456",
		"TICKET_KEY": "ABCDEFGHIJKLMNOPQRSTUVWXYZ123456", "PUBLIC_URL": "https://tickets.example/",
		"STRIPE_SECRET_KEY": "sk_test_x", "STRIPE_WEBHOOK_SECRET": "whsec_x", "STRIPE_API_BASE": "http://localhost:8090",
		"IP_LIMIT_PER_MINUTE": "500000", "SIGN_IN_LIMIT_PER_MINUTE": "400000",
		"ADMIN_USERNAME": "boss", "ADMIN_PASSWORD_HASH": bcryptHash,
		"METRICS_ADDR": ":9464", "OTEL_EXPORTER_OTLP_ENDPOINT": "http://localhost:4318", "TRACE_RATIO": "0.05",
		"SHUTDOWN_DELAY": "15s", "SMTP_ADDR": "mail.example:587", "SMTP_USERNAME": "seatgate", "SMTP_PASSWORD": "secret", "EMAIL_FROM": "The Hall <hall@tickets.example>",
		"SKIP_SIGN_IN_CODE": "true", "TMDB_READ_TOKEN": "eyJ-for-tests", "TMDB_API_BASE": "http://localhost:8091",
	}))
	require.NoError(t, err)
	require.Equal(t, config.Config{
		DatabaseURL: "postgres://x", HTTPAddr: ":9000", LogLevel: slog.LevelDebug,
		RedisURL:   "redis://x",
		SessionKey: []byte("12345678901234567890123456789012"), TokenKey: []byte("abcdefghijklmnopqrstuvwxyz123456"),
		TicketKey: []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZ123456"), PublicURL: "https://tickets.example",
		StripeSecretKey: "sk_test_x", StripeWebhookSecret: "whsec_x", StripeAPIBase: "http://localhost:8090",
		IPLimitPerMinute: 500000, SignInLimitPerMinute: 400000,
		SMTP: email.SMTPConfig{
			Addr: "mail.example:587", Username: "seatgate", Password: "secret",
			From: mail.Address{Name: "The Hall", Address: "hall@tickets.example"},
		},
		SkipSignInCode: true,
		AdminUsername:  "boss", AdminPasswordHash: []byte(bcryptHash),
		MetricsAddr: ":9464", TracesEndpoint: "http://localhost:4318", TraceRatio: 0.05,
		ShutdownDelay: 15 * time.Second,
		TMDBReadToken: "eyJ-for-tests", TMDBAPIBase: "http://localhost:8091",
	}, cfg)
}

func TestLoadReportsAllProblemsAtOnce(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"LOG_LEVEL": "loud", "SESSION_KEY": "short", "TOKEN_KEY": "short", "TICKET_KEY": "short", "PUBLIC_URL": "localhost:8080", "INSECURE_COOKIES": "maybe",
		"IP_LIMIT_PER_MINUTE": "many", "SIGN_IN_LIMIT_PER_MINUTE": "0",
		"ADMIN_PASSWORD_HASH": "my password", "OTEL_EXPORTER_OTLP_ENDPOINT": "localhost:4318", "TRACE_RATIO": "5",
		"SHUTDOWN_DELAY": "15", "SMTP_ADDR": "localhost", "SMTP_PASSWORD": "mail secret", "EMAIL_FROM": "nobody", "SKIP_SIGN_IN_CODE": "perhaps", "TMDB_READ_TOKEN": "0123456789",
	}))
	require.ErrorContains(t, err, "DATABASE_URL")
	require.ErrorContains(t, err, "SESSION_KEY")
	require.ErrorContains(t, err, "TOKEN_KEY")
	require.ErrorContains(t, err, "TICKET_KEY")
	require.ErrorContains(t, err, "PUBLIC_URL")
	require.ErrorContains(t, err, "INSECURE_COOKIES")
	require.ErrorContains(t, err, "LOG_LEVEL")
	require.ErrorContains(t, err, "IP_LIMIT_PER_MINUTE")
	require.ErrorContains(t, err, "SIGN_IN_LIMIT_PER_MINUTE")
	require.ErrorContains(t, err, "ADMIN_USERNAME")
	require.ErrorContains(t, err, "OTEL_EXPORTER_OTLP_ENDPOINT")
	require.ErrorContains(t, err, "TRACE_RATIO")
	require.ErrorContains(t, err, "SHUTDOWN_DELAY")
	require.ErrorContains(t, err, "ADMIN_PASSWORD_HASH")
	require.ErrorContains(t, err, "TMDB_READ_TOKEN")
	require.ErrorContains(t, err, "SMTP_ADDR")
	require.ErrorContains(t, err, "SMTP_USERNAME")
	require.ErrorContains(t, err, "EMAIL_FROM")
	require.NotContains(t, err.Error(), "mail secret")
	require.ErrorContains(t, err, "SKIP_SIGN_IN_CODE")
	require.NotContains(t, err.Error(), "my password")
	require.NotContains(t, err.Error(), "0123456789")
}

func TestLiveStripeKeysAreRefusedAndNotRepeated(t *testing.T) {
	load := func(key string) error {
		_, err := config.Load(env(map[string]string{"DATABASE_URL": "postgres://x", "STRIPE_SECRET_KEY": key}))
		return err
	}
	for _, key := range []string{"sk_" + "live_123", "rk_" + "live_123", "pk_test_123", "123"} {
		err := load(key)
		require.ErrorContains(t, err, "STRIPE_SECRET_KEY")
		require.NotContains(t, err.Error(), key)
	}
	require.NoError(t, load("sk_test_123"))
	require.NoError(t, load("rk_test_123"))
}
