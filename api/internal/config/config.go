// Package config reads settings from environment variables.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
)

type Config struct {
	DatabaseURL string
	HTTPAddr    string
	LogLevel    slog.Level
	// SessionKey signs session cookies. Only the api needs it, so it can be empty.
	SessionKey    []byte
	SecureCookies bool
}

const minKeyLength = 32

// Load reads and checks every variable, and reports all problems together.
// It takes getenv as an argument so tests don't have to change the real
// environment. Pass os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		DatabaseURL:   getenv("DATABASE_URL"),
		HTTPAddr:      cmp.Or(getenv("HTTP_ADDR"), ":8080"), // the first value that isn't empty
		SecureCookies: true,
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
	if key := getenv("SESSION_KEY"); key != "" {
		if len(key) < minKeyLength {
			errs = append(errs, fmt.Errorf("SESSION_KEY must have at least %d characters", minKeyLength))
		}
		cfg.SessionKey = []byte(key)
	}
	if insecure := getenv("INSECURE_COOKIES"); insecure != "" {
		b, err := strconv.ParseBool(insecure)
		if err != nil {
			errs = append(errs, fmt.Errorf("INSECURE_COOKIES: %w", err))
		}
		cfg.SecureCookies = !b
	}
	return cfg, errors.Join(errs...)
}
