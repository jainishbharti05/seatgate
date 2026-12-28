// Command seatgate is the whole backend. The first argument picks what this
// process does: "api" serves HTTP, "worker" runs background jobs, "migrate" updates the
// database schema, and "import-movies" copies films from TMDB.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/config"
	"github.com/jainishbharti05/seatgate/api/internal/email"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/gate"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/monitor"
	"github.com/jainishbharti05/seatgate/api/internal/movies"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/ratelimit"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/telemetry"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
	"github.com/jainishbharti05/seatgate/api/internal/title"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
	"github.com/jainishbharti05/seatgate/api/internal/worker"
)

const (
	// docs/ARCHITECTURE.md lists the pools.
	bookingPoolSize = 20
	readPoolSize    = 4 // more made holds slower, see docs/LOAD_TESTS.md
	workerPoolSize  = 8

	// userLimitPerMinute is twice what the page asks while it waits for a payment.
	userLimitPerMinute = 120

	// adminSignInLimit is how many passwords one address can try in a minute.
	adminSignInLimit = 10

	// writeTimeout is well above requestTimeout in package httpapi, so it only
	// ends answers to clients that hardly read them. The live seat map sets its own.
	writeTimeout    = 30 * time.Second
	shutdownTimeout = 10 * time.Second
	sweepInterval   = time.Second
	cleanupInterval = time.Hour
	auditInterval   = time.Hour
	paymentInterval = 250 * time.Millisecond
	emailInterval   = 250 * time.Millisecond
	admitInterval   = 250 * time.Millisecond
	expiryInterval  = time.Minute
)

// main only connects run to the real process. run returns errors instead of
// exiting, so deferred cleanup happens and tests can call it.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "seatgate:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) != 1 || !slices.Contains([]string{"api", "worker", "migrate", "import-movies"}, args[0]) {
		return errors.New("usage: seatgate api|worker|migrate|import-movies")
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := slog.New(telemetry.LogTraceIDs(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: cfg.LogLevel})))

	switch args[0] {
	case "migrate":
		return store.Migrate(ctx, cfg.DatabaseURL, logger)
	case "import-movies":
		return importMovies(ctx, cfg, logger)
	case "worker":
		return runWorker(ctx, cfg, logger)
	default:
		return runAPI(ctx, cfg, logger)
	}
}

func importMovies(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if err := required("TMDB_READ_TOKEN", cfg.TMDBReadToken != ""); err != nil {
		return err
	}
	pool, err := newPool(ctx, cfg, "import", 1)
	if err != nil {
		return err
	}
	defer pool.Close()
	result, err := movies.Import(ctx, pool, movies.NewTMDB(cfg.TMDBAPIBase, cfg.TMDBReadToken))
	// Also after an error, because each film is saved as soon as it is complete.
	logger.Info("imported movies", "films", result.Films, "new_showtimes", result.NewShowtimes)
	return err
}

// runWorker runs the background jobs until ctx is cancelled. Several workers
// can run at the same time.
func runWorker(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if err := errors.Join(
		required("REDIS_URL", cfg.RedisURL != ""),
		required("STRIPE_SECRET_KEY", cfg.StripeSecretKey != ""),
		required("TICKET_KEY", len(cfg.TicketKey) > 0),
		required("PUBLIC_URL", cfg.PublicURL != ""),
	); err != nil {
		return err
	}
	stopTelemetry, err := startTelemetry(ctx, "seatgate-worker", cfg, logger)
	if err != nil {
		return err
	}
	defer stopTelemetry()
	pool, err := newPool(ctx, cfg, "worker", workerPoolSize)
	if err != nil {
		return err
	}
	defer pool.Close()
	rdb, err := connectRedis(cfg, logger)
	if err != nil {
		return err
	}
	defer rdb.Close()
	admitter := waitroom.NewAdmitter(rdb, pool)
	sweep, err := newSweeper(pool, rdb)
	if err != nil {
		return err
	}
	payments := payment.NewService(pool, payment.NewStripe(cfg.StripeSecretKey, cfg.StripeAPIBase), logger)
	payments.OnConfirmed = booking.NewConfirmation(ticket.NewCodes(cfg.TicketKey), cfg.PublicURL).Queue

	logger.Info("worker started")
	var jobs sync.WaitGroup
	jobs.Go(func() {
		worker.Every(ctx, logger, "sweep expired holds", sweepInterval, func(ctx context.Context) error {
			swept, err := sweep(ctx)
			if swept > 0 {
				logger.Info("expired holds", "count", swept)
			}
			return err
		})
	})
	jobs.Go(func() { worker.Every(ctx, logger, "admit people", admitInterval, admitter.Admit) })
	jobs.Go(func() { worker.Every(ctx, logger, "set expiry of queues", expiryInterval, admitter.SetExpiry) })
	if cfg.SMTP.Addr != "" {
		outbox := email.NewOutbox(pool, email.NewSMTP(cfg.SMTP), logger)
		jobs.Go(func() { worker.Every(ctx, logger, "send emails", emailInterval, outbox.Work) })
		jobs.Go(func() {
			worker.Every(ctx, logger, "delete expired emails", expiryInterval, func(ctx context.Context) error {
				deleted, err := outbox.DeleteExpired(ctx)
				if deleted > 0 {
					logger.Error("gave up emails that could not be sent in time", "count", deleted)
				}
				return err
			})
		})
	} else {
		logger.Warn("SMTP_ADDR is not set, so no emails are sent")
	}
	jobs.Go(func() {
		worker.Every(ctx, logger, "delete old sign-in codes", cleanupInterval, func(ctx context.Context) error {
			_, err := auth.DeleteOldCodes(ctx, pool)
			return err
		})
	})
	jobs.Go(func() {
		worker.Every(ctx, logger, "delete old idempotency keys", cleanupInterval, func(ctx context.Context) error {
			deleted, err := idempotency.DeleteOld(ctx, pool)
			if deleted > 0 {
				logger.Info("deleted old idempotency keys", "count", deleted)
			}
			return err
		})
	})
	jobs.Go(func() {
		worker.Every(ctx, logger, "delete old webhooks", cleanupInterval, func(ctx context.Context) error {
			deleted, err := payments.DeleteOldWebhooks(ctx)
			if deleted > 0 {
				logger.Info("deleted old webhooks", "count", deleted)
			}
			return err
		})
	})
	jobs.Go(func() {
		worker.Every(ctx, logger, "forget old films", cleanupInterval, func(ctx context.Context) error {
			forgotten, err := movies.ForgetOld(ctx, pool)
			if forgotten > 0 {
				logger.Info("deleted what TMDB allows for six months only", "films", forgotten)
			}
			return err
		})
	})
	// Two loops, so a slow answer from Stripe doesn't hold up webhooks.
	jobs.Go(func() { worker.Every(ctx, logger, "process webhooks", paymentInterval, payments.ProcessWebhooks) })
	jobs.Go(func() { worker.Every(ctx, logger, "finish payments", paymentInterval, payments.Work) })
	jobs.Go(func() {
		worker.Every(ctx, logger, "audit", auditInterval, func(ctx context.Context) error {
			problems, err := payments.Audit(ctx)
			if err == nil {
				logger.Info("audit finished", "problems", problems)
			}
			return err
		})
	})
	jobs.Wait()
	logger.Info("worker stopped")
	return nil
}

func runAPI(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if err := errors.Join(
		required("REDIS_URL", cfg.RedisURL != ""),
		required("SESSION_KEY", len(cfg.SessionKey) > 0),
		required("TOKEN_KEY", len(cfg.TokenKey) > 0),
		required("TICKET_KEY", len(cfg.TicketKey) > 0),
		required("STRIPE_SECRET_KEY", cfg.StripeSecretKey != ""),
		required("STRIPE_WEBHOOK_SECRET", cfg.StripeWebhookSecret != ""),
	); err != nil {
		return err
	}
	if cfg.SkipSignInCode {
		logger.Warn("SKIP_SIGN_IN_CODE is on, so anyone can sign in as anyone")
	}
	// Everything below runs until ctx ends, which is a moment after the signal to
	// stop. Until then only /healthz changes its answer.
	stopping := ctx.Done()
	ctx, stop := delayCancel(ctx, cfg.ShutdownDelay)
	defer stop()
	stopTelemetry, err := startTelemetry(ctx, "seatgate-api", cfg, logger)
	if err != nil {
		return err
	}
	defer stopTelemetry()
	// Separate pools, so people looking at the seat map can't use up the
	// connections that bookings need.
	bookingPool, err := newPool(ctx, cfg, "booking", bookingPoolSize)
	if err != nil {
		return err
	}
	defer bookingPool.Close()
	readPool, err := newPool(ctx, cfg, "read", readPoolSize)
	if err != nil {
		return err
	}
	defer readPool.Close()
	rdb, err := connectRedis(cfg, logger)
	if err != nil {
		return err
	}
	defer rdb.Close()
	tokens := waitroom.NewTokens(cfg.TokenKey)
	// With the booking pool, because joining must not wait behind the seat map.
	// It reads each event once every few seconds.
	room := waitroom.NewRoom(rdb, bookingPool, tokens, logger)

	if cfg.MetricsAddr != "" {
		// Its own connection, so the metrics still arrive when the others are busy.
		monitorPool, err := newPool(ctx, cfg, "monitor", 1)
		if err != nil {
			return err
		}
		defer monitorPool.Close()
		stopMonitor, err := monitor.Start(monitorPool, room, logger)
		if err != nil {
			return err
		}
		defer stopMonitor()
	}

	payments := payment.NewService(bookingPool, payment.NewStripe(cfg.StripeSecretKey, cfg.StripeAPIBase), logger)
	seats, err := newSeats(ctx, bookingPool, readPool, rdb, payments, logger)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	return serve(ctx, logger, ln, httpapi.New(httpapi.Deps{
		Logger:        logger,
		Titles:        title.NewService(readPool),
		Events:        event.NewService(readPool),
		Seats:         seats.hub,
		Holds:         seats.holds,
		Payments:      seats.payments,
		Bookings:      booking.NewService(readPool, ticket.NewCodes(cfg.TicketKey)),
		Cancellations: booking.NewService(bookingPool, ticket.NewCodes(cfg.TicketKey)),
		Webhooks:      payment.NewInbox(readPool, cfg.StripeWebhookSecret),
		Auth:          auth.NewService(readPool, cfg.SessionKey),
		Admin:         auth.NewAdmin(cfg.AdminUsername, cfg.AdminPasswordHash, cfg.SessionKey),
		Gate:          gate.NewService(readPool, ticket.NewCodes(cfg.TicketKey)),
		Queue:         room,
		Admissions:    tokens,
		RateLimiter:   ratelimit.New(rdb, logger),
		Limits: httpapi.Limits{
			IP:          perMinute(cfg.IPLimitPerMinute),
			SignIn:      perMinute(cfg.SignInLimitPerMinute),
			User:        perMinute(userLimitPerMinute),
			AdminSignIn: ratelimit.Limit{PerMinute: adminSignInLimit, Burst: adminSignInLimit},
		},
		SkipSignInCode: cfg.SkipSignInCode,
		PingPostgres:   bookingPool.Ping,
		PingRedis:      func(ctx context.Context) error { return rdb.Ping(ctx).Err() },
		Stopping:       stopping,
		SecureCookies:  cfg.SecureCookies,
	}))
}

// delayCancel returns a context that ends some time after its parent. Call
// cancel to end it at once.
func delayCancel(parent context.Context, delay time.Duration) (ctx context.Context, cancel context.CancelFunc) {
	if delay == 0 {
		return context.WithCancel(parent)
	}
	ctx, cancel = context.WithCancel(context.WithoutCancel(parent))
	context.AfterFunc(parent, func() { time.AfterFunc(delay, cancel) })
	return ctx, cancel
}

// seats is the part of the api that depends on who decides who owns a seat. The
// build tag picks the newSeats that fills it, see seats.go.
type seats struct {
	holds    httpapi.Holds
	payments httpapi.Payments
	hub      httpapi.Seats
}

// perMinute lets half a minute's worth of requests through at once, because
// opening a page sends several.
func perMinute(n int) ratelimit.Limit {
	return ratelimit.Limit{PerMinute: n, Burst: max(1, n/2)}
}

// required returns an error that names a missing setting.
func required(name string, set bool) error {
	if set {
		return nil
	}
	return fmt.Errorf("%s is required", name)
}

func startTelemetry(ctx context.Context, service string, cfg config.Config, logger *slog.Logger) (stop func(), err error) {
	return telemetry.Start(ctx, telemetry.Config{
		Service: service, TracesEndpoint: cfg.TracesEndpoint, TraceRatio: cfg.TraceRatio, MetricsAddr: cfg.MetricsAddr,
	}, logger)
}

// newPool also publishes how busy the pool is, under its name.
func newPool(ctx context.Context, cfg config.Config, name string, maxConns int32) (*pgxpool.Pool, error) {
	pool, err := store.NewPool(ctx, cfg.DatabaseURL, maxConns)
	if err != nil {
		return nil, err
	}
	if err := otelpgx.RecordStats(pool, otelpgx.WithStatsAttributes(attribute.String("pool", name))); err != nil {
		pool.Close()
		return nil, fmt.Errorf("measure pool %s: %w", name, err)
	}
	return pool, nil
}

func connectRedis(cfg config.Config, logger *slog.Logger) (*redis.Client, error) {
	redis.SetLogger(redisLogger{logger})
	rdb, err := waitroom.Connect(cfg.RedisURL)
	if err != nil {
		return nil, err
	}
	// Without the statements, because they have addresses and user ids in them.
	err = redisotel.InstrumentTracing(rdb, redisotel.WithDBStatement(false), redisotel.WithCallerEnabled(false), redisotel.WithDialFilter(true))
	if err != nil {
		return nil, errors.Join(err, rdb.Close())
	}
	return rdb, nil
}

// redisLogger turns the messages of the Redis library into our log format. They
// are for debugging, because a failed command also returns an error.
type redisLogger struct{ logger *slog.Logger }

func (l redisLogger) Printf(ctx context.Context, format string, v ...any) {
	l.logger.DebugContext(ctx, "redis library", "message", fmt.Sprintf(format, v...))
}

// serve answers requests until ctx is cancelled, then stops accepting new
// connections and gives running requests a moment to finish.
func serve(ctx context.Context, logger *slog.Logger, ln net.Listener, handler http.Handler) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second, // closes clients that send headers very slowly
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	// Serve blocks, so it runs in its own goroutine and reports over a channel.
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	logger.Info("listening", "addr", ln.Addr().String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	// ctx is already cancelled, so the grace period needs a fresh context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
