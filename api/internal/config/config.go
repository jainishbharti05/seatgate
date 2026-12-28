// Package config reads settings from environment variables.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/jainishbharti05/seatgate/api/internal/email"
)

type Config struct {
	DatabaseURL string
	RedisURL    string // for the api and the worker
	HTTPAddr    string
	LogLevel    slog.Level
	// SessionKey signs session cookies. Only the api needs it, so it can be empty.
	SessionKey []byte
	// TokenKey signs the tokens of the waiting room. Again only for the api.
	TokenKey []byte
	// TicketKey signs the codes on tickets. The api shows them and the worker
	// emails them, so both need the same one.
	TicketKey     []byte
	SecureCookies bool
	// The admin of the api. Without a hash nobody can sign in as admin.
	AdminUsername     string
	AdminPasswordHash []byte
	// The api and the worker need the Stripe key, and only the api the webhook
	// secret. An empty base means Stripe itself, and fakepay sets it.
	StripeSecretKey     string
	StripeWebhookSecret string
	StripeAPIBase       string
	// SMTP is the mail server of the worker. Without an address, emails wait and
	// nobody gets a code.
	SMTP email.SMTPConfig
	// PublicURL is where people open the web app, for links in emails. Only the
	// worker needs it. It has no slash at the end.
	PublicURL string
	// SkipSignInCode lets everyone sign in as anyone. Only for load tests.
	SkipSignInCode bool
	// Only `seatgate import-movies` needs these.
	TMDBReadToken string
	TMDBAPIBase   string
	// How many requests and sign-ins one address may send. Load tests raise
	// them, because all their shoppers share one address.
	IPLimitPerMinute     int
	SignInLimitPerMinute int
	// Where to serve metrics and send traces. Empty means neither.
	MetricsAddr    string
	TracesEndpoint string
	TraceRatio     float64 // the share of traces to keep, from 0 to 1
	// ShutdownDelay is how long the api keeps working after it was told to stop,
	// so that a load balancer can notice. Without one it stops at once.
	ShutdownDelay time.Duration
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

		SMTP: email.SMTPConfig{
			Addr: getenv("SMTP_ADDR"), Username: getenv("SMTP_USERNAME"), Password: getenv("SMTP_PASSWORD"),
			// The domain .example can't belong to anyone.
			From: mail.Address{Name: "SeatGate", Address: "tickets@seatgate.example"},
		},

		TMDBReadToken: getenv("TMDB_READ_TOKEN"),
		TMDBAPIBase:   cmp.Or(getenv("TMDB_API_BASE"), "https://api.themoviedb.org"),

		MetricsAddr:    getenv("METRICS_ADDR"),
		TracesEndpoint: getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), // OpenTelemetry's usual name
		TraceRatio:     1,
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
	cfg.TicketKey = readKey("TICKET_KEY")
	if insecure := getenv("INSECURE_COOKIES"); insecure != "" {
		b, err := strconv.ParseBool(insecure)
		if err != nil {
			errs = append(errs, fmt.Errorf("INSECURE_COOKIES: %w", err))
		}
		cfg.SecureCookies = !b
	}
	if skip := getenv("SKIP_SIGN_IN_CODE"); skip != "" {
		var err error
		if cfg.SkipSignInCode, err = strconv.ParseBool(skip); err != nil {
			errs = append(errs, fmt.Errorf("SKIP_SIGN_IN_CODE: %w", err))
		}
	}
	if addr := cfg.SMTP.Addr; addr != "" {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			errs = append(errs, errors.New("SMTP_ADDR must be a host and a port, such as localhost:1025"))
		}
	}
	if (cfg.SMTP.Username == "") != (cfg.SMTP.Password == "") {
		errs = append(errs, errors.New("SMTP_USERNAME and SMTP_PASSWORD need each other"))
	}
	if from := getenv("EMAIL_FROM"); from != "" {
		address, err := mail.ParseAddress(from)
		if err != nil {
			errs = append(errs, errors.New("EMAIL_FROM must be an address such as SeatGate <tickets@example.com>"))
		} else {
			cfg.SMTP.From = *address
		}
	}
	if address := getenv("PUBLIC_URL"); address != "" {
		u, err := url.Parse(address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("PUBLIC_URL must be a URL such as http://localhost:8080"))
		}
		cfg.PublicURL = strings.TrimRight(address, "/")
	}
	if hash := getenv("ADMIN_PASSWORD_HASH"); hash != "" {
		cfg.AdminUsername, cfg.AdminPasswordHash = getenv("ADMIN_USERNAME"), []byte(hash)
		if cfg.AdminUsername == "" {
			errs = append(errs, errors.New("ADMIN_USERNAME is required with ADMIN_PASSWORD_HASH"))
		}
		// The message leaves the value out, because it could be the password.
		if _, err := bcrypt.Cost(cfg.AdminPasswordHash); err != nil {
			errs = append(errs, errors.New("ADMIN_PASSWORD_HASH must be a bcrypt hash"))
		}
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
	if endpoint := cfg.TracesEndpoint; endpoint != "" {
		if u, err := url.Parse(endpoint); err != nil || u.Host == "" {
			errs = append(errs, errors.New("OTEL_EXPORTER_OTLP_ENDPOINT must be a URL such as http://localhost:4318"))
		}
	}
	// TMDB shows two keys next to each other. The message leaves the value out,
	// because it is a secret either way.
	if token := cfg.TMDBReadToken; token != "" && !strings.HasPrefix(token, "eyJ") {
		errs = append(errs, errors.New("TMDB_READ_TOKEN must be the API Read Access Token, the long one that starts with eyJ, and not the API Key"))
	}
	if text := getenv("TRACE_RATIO"); text != "" {
		ratio, err := strconv.ParseFloat(text, 64)
		if err != nil || !(ratio >= 0 && ratio <= 1) { // written this way, it refuses NaN too
			errs = append(errs, errors.New("TRACE_RATIO must be a number from 0 to 1"))
		}
		cfg.TraceRatio = ratio
	}
	if text := getenv("SHUTDOWN_DELAY"); text != "" {
		delay, err := time.ParseDuration(text)
		if err != nil || delay < 0 {
			errs = append(errs, errors.New("SHUTDOWN_DELAY must be a duration such as 10s"))
		}
		cfg.ShutdownDelay = delay
	}
	// The message leaves the key out, because it could be a live one.
	if key := cfg.StripeSecretKey; key != "" && !strings.HasPrefix(key, "sk_test_") && !strings.HasPrefix(key, "rk_test_") {
		errs = append(errs, errors.New("STRIPE_SECRET_KEY must start with sk_test_ or rk_test_, live keys are refused"))
	}
	return cfg, errors.Join(errs...)
}
