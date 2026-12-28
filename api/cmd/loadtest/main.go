// Command loadtest does the parts of a load test that k6 can't. "event" creates
// an event to sell, "pages" keeps the shoppers' live seat maps open, "watch"
// records a sale in which things break, and "check" compares what the shoppers
// were told with what is in Postgres and at fakepay. loadtest/run.sh runs them
// around k6.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/config"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// finishTimeout is how long payments may take to finish after the last shopper
// has left. A lost webhook is noticed after 15 to 45 seconds.
const finishTimeout = 90 * time.Second

var errFailed = errors.New("the load test failed")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := execute(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	usage := errors.New("usage: loadtest event spike|sale|cancel|limits|compare|failure | loadtest pages|watch EVENT_ID | loadtest check|cancel|record|failure EVENT_ID SHOPPERS RESULTS_FOLDER | loadtest compare SHOPPERS RESULTS_FOLDER")
	if len(args) == 0 {
		return usage
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	if args[0] == "compare" && len(args) == 3 {
		return writeCompareTable(out, args[2], getenv("MACHINE"), getenv("COMMIT"), args[1])
	}
	if cfg.StripeAPIBase == "" {
		return errors.New("STRIPE_API_BASE is empty, and a load test must never use the real Stripe")
	}
	pool, err := store.NewPool(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer pool.Close()

	switch {
	case args[0] == "event" && len(args) == 2:
		sale, ok := sales[args[1]]
		if !ok {
			return usage
		}
		id, err := createEvent(ctx, pool, sale)
		if err != nil {
			return fmt.Errorf("create event: %w", err)
		}
		_, err = fmt.Fprintln(out, id)
		return err
	case args[0] == "pages" && len(args) == 2:
		eventID, err := uuid.Parse(args[1])
		if err != nil {
			return fmt.Errorf("event id: %w", err)
		}
		return servePages(ctx, pool, eventID, getenv("API_URL"))
	case args[0] == "watch" && len(args) == 2:
		eventID, err := uuid.Parse(args[1])
		if err != nil {
			return fmt.Errorf("event id: %w", err)
		}
		rdb, err := waitroom.Connect(cfg.RedisURL)
		if err != nil {
			return err
		}
		defer rdb.Close()
		room := waitroom.NewRoom(rdb, pool, nil, slog.New(slog.DiscardHandler)) // only to count people
		return serveWatch(ctx, newWatcher(pool, room, eventID, getenv("API_URL"), out))
	case (args[0] == "check" || args[0] == "cancel" || args[0] == "record" || args[0] == "failure") && len(args) == 4:
		eventID, err := uuid.Parse(args[1])
		if err != nil {
			return fmt.Errorf("event id: %w", err)
		}
		users, err := strconv.Atoi(args[2])
		if err != nil {
			return fmt.Errorf("number of shoppers: %w", err)
		}
		r, k6, err := measure(ctx, pool, cfg, eventID, users, args[3], getenv)
		if err != nil {
			return err
		}
		r.canceling = args[0] == "cancel"
		if args[0] == "record" { // one run of a comparison, which can fail on purpose
			return json.NewEncoder(out).Encode(newCompareRow(r, k6))
		}
		if args[0] == "failure" {
			if r.timeline, err = readTimeline(args[3]); err != nil {
				return fmt.Errorf("read timeline: %w", err)
			}
			r.outages = outages(r.timeline)
		}
		return report(r, k6, getenv, out)
	default:
		return usage
	}
}

// measure collects everything that is known about a load test after it.
func measure(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, eventID uuid.UUID, users int, folder string, getenv func(string) string) (run, summary, error) {
	shoppersFile, err := os.Open(filepath.Join(folder, "shoppers.jsonl"))
	if err != nil {
		return run{}, summary{}, err
	}
	defer shoppersFile.Close()
	shoppers, err := readShoppers(shoppersFile)
	if err != nil {
		return run{}, summary{}, fmt.Errorf("read what the shoppers reported: %w", err)
	}
	k6, err := readSummary(filepath.Join(folder, "summary.json"))
	if err != nil {
		return run{}, summary{}, fmt.Errorf("read k6 summary: %w", err)
	}

	r := run{users: users, shoppers: shoppers, serverErrors: k6.value("server_errors", "rate")}
	// First, because the payments that load waits for change the seats.
	if r.live, err = readLiveReport(ctx, getenv("PAGES_URL")); err != nil {
		return run{}, summary{}, fmt.Errorf("read what the pages show: %w", err)
	}
	return r, k6, r.load(ctx, pool, cfg, eventID)
}

func report(r run, k6 summary, getenv func(string) string, out io.Writer) error {
	results := check(r)
	write(out, r, k6, results, getenv("MACHINE"), getenv("COMMIT"))
	for _, result := range results {
		if len(result.problems) > 0 {
			return errFailed
		}
	}
	return nil
}

// sale is how one scenario lets people in.
type sale struct {
	lobby          time.Duration
	admitPerMinute int
	paymentSeconds int
}

var sales = map[string]sale{
	"spike":  {0, 100_000, 60},             // no limit in practice
	"sale":   {30 * time.Second, 1500, 60}, // time for everyone to arrive before it opens
	"cancel": {0, 100_000, 60},             // like spike, but many cancel, see loadtest/cancel.js
	"limits": {0, 100_000, 60},
	// Payments time out while others still look for seats, see SLOW_PAYMENTS in
	// loadtest/shopper.js.
	"compare": {0, 100_000, 30},
	// Slow, so that seats are still being sold when the last thing breaks.
	"failure": {30 * time.Second, 90, 60},
}

// createEvent adds an event with 500 seats. Holds are short, so abandoned seats
// come back while the shoppers are still there. It starts late enough that
// bookings can be canceled.
func createEvent(ctx context.Context, pool *pgxpool.Pool, s sale) (id uuid.UUID, err error) {
	err = pool.QueryRow(ctx, `
		WITH title AS (
			INSERT INTO titles (name, category) VALUES ('Load test ' || to_char(now(), 'YYYY-MM-DD HH24:MI:SS.US'), 'concert')
			RETURNING id
		), venue AS (
			INSERT INTO venues (name, city) VALUES ('Main Hall', 'Load test')
			ON CONFLICT (lower(city), lower(name)) DO UPDATE SET name = venues.name RETURNING id
		), event AS (
			INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute, hold_seconds, payment_seconds)
			SELECT title.id, venue.id, now() + interval '2 days', now(), now() + $1, $2, 20, $3 FROM title, venue
			RETURNING id
		), new_sections AS (
			INSERT INTO sections (event_id, name, price_cents, position)
			SELECT event.id, s.name, s.price_cents, s.position
			FROM event CROSS JOIN (VALUES ('Floor', 12000, 1), ('Lower', 8000, 2), ('Balcony', 4500, 3)) s (name, price_cents, position)
			RETURNING id, event_id, position
		), new_seats AS (
			INSERT INTO seats (event_id, section_id, row_label, seat_number)
			SELECT s.event_id, s.id, chr(64 + r), n
			FROM new_sections s
			CROSS JOIN LATERAL generate_series(1, CASE s.position WHEN 3 THEN 5 ELSE 10 END) r
			CROSS JOIN generate_series(1, 20) n
			ORDER BY s.position, r, n
		)
		SELECT id FROM event`, s.lobby, s.admitPerMinute, s.paymentSeconds).Scan(&id)
	return id, err
}
