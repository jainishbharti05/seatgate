// Package config reads settings from environment variables.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL string
	RedisURL    string // for the api and the worker
	HTTPAddr    string
	LogLevel    slog.Level
	// SessionKey signs session cookies. Only the api needs it, so it can be empty.
	SessionKey []byte
	// TokenKey signs the tokens of the waiting room. Again only for the api.
	TokenKey      []byte
	SecureCookies bool
	// The api and the worker need the Stripe key, and only the api the webhook
	// secret. An empty base means Stripe itself, and fakepay sets it.
	StripeSecretKey     string
	StripeWebhookSecret string
	StripeAPIBase       string
	// How many requests and sign-ins one address may send. Load tests raise
	// them, because all their shoppers share one address.
	IPLimitPerMinute     int
	SignInLimitPerMinute int
}

const minKeyLength = 32

// Load reads and checks every variable, and reports all problems together.
// It takes getenv as an argument so tests don't have to change the real
// environment. Pass os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		DatabaseURL:   getenv("DATABASE_URL"),
		RedisURL:      getenv("REDIS_URL"),
		HTTPAddr:      cmp.Or(getenv("HTTP_ADDR"), ":8080"), // the first value that isn't empty
		SecureCookies: true,

		StripeSecretKey:     getenv("STRIPE_SECRET_KEY"),
		StripeWebhookSecret: getenv("STRIPE_WEBHOOK_SECRET"),
		StripeAPIBase:       getenv("STRIPE_API_BASE"),
	}
	var errs []error
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if level := getenv("LOG_LEVEL"); level != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(level)); err != nil {
			errs = append(errs, fmt.Errorf("LOG_LEVEL: %w", err))
		}
	}
	readKey := func(name string) []byte {
		key := getenv(name)
		if key == "" {
			return nil
		}
		if len(key) < minKeyLength {
			errs = append(errs, fmt.Errorf("%s must have at least %d characters", name, minKeyLength))
		}
		return []byte(key)
	}
	cfg.SessionKey = readKey("SESSION_KEY")
	cfg.TokenKey = readKey("TOKEN_KEY")
	if insecure := getenv("INSECURE_COOKIES"); insecure != "" {
		b, err := strconv.ParseBool(insecure)
		if err != nil {
			errs = append(errs, fmt.Errorf("INSECURE_COOKIES: %w", err))
		}
		cfg.SecureCookies = !b
	}
	readLimit := func(name string, otherwise int) int {
		text := getenv(name)
		if text == "" {
			return otherwise
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			errs = append(errs, fmt.Errorf("%s must be a whole number above 0", name))
		}
		return n
	}
	// Generous, because a whole office or a phone network can share one address.
	cfg.IPLimitPerMinute = readLimit("IP_LIMIT_PER_MINUTE", 1200)
	cfg.SignInLimitPerMinute = readLimit("SIGN_IN_LIMIT_PER_MINUTE", 60)
	// The message leaves the key out, because it could be a live one.
	if key := cfg.StripeSecretKey; key != "" && !strings.HasPrefix(key, "sk_test_") && !strings.HasPrefix(key, "rk_test_") {
		errs = append(errs, errors.New("STRIPE_SECRET_KEY must start with sk_test_ or rk_test_, live keys are refused"))
	}
	return cfg, errors.Join(errs...)
}
