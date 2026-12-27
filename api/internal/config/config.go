// Package config reads settings from environment variables.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
)

type Config struct {
	DatabaseURL string
	HTTPAddr    string
	LogLevel    slog.Level
}

// Load reads and checks every variable, and reports all problems together.
// It takes getenv as an argument so tests don't have to change the real
// environment. Pass os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		DatabaseURL: getenv("DATABASE_URL"),
		HTTPAddr:    cmp.Or(getenv("HTTP_ADDR"), ":8080"), // the first value that isn't empty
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
	return cfg, errors.Join(errs...)
}
