package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

const metrics = `{"state":{"testRunDurationMs":61000},"metrics":{
	"server_errors":{"values":{"rate":0,"passes":0,"fails":1200}},
	"hold_ms":{"values":{"med":4,"p(95)":21.5,"p(99)":40,"max":55,"count":9}}}}`

func TestEventAndCheck(t *testing.T) {
	pool := testdb.OwnPool(t)
	payments := httptest.NewServer(fakepay.New(fakepay.Config{}))
	defer payments.Close()
	live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"pages":7,"compared":1,"delay_ms":{"p(95)":123.4,"count":50}}`)
	}))
	defer live.Close()
	getenv := func(name string) string {
		return map[string]string{
			"DATABASE_URL": pool.Config().ConnString(), "STRIPE_SECRET_KEY": "sk_test_unused",
			"STRIPE_API_BASE": payments.URL, "PAGES_URL": live.URL, "MACHINE": "a test machine", "COMMIT": "abc1234",
		}[name]
	}

	var out bytes.Buffer
	require.NoError(t, execute(t.Context(), []string{"event", "sale"}, getenv, &out))
	eventID, err := uuid.Parse(strings.TrimSpace(out.String()))
	require.NoError(t, err)
	lobby := testdb.QueryOne[int](t, pool, `SELECT extract(epoch FROM sale_starts_at - now())::int FROM events WHERE id = $1`, eventID)
	require.InDelta(t, 30, lobby, 5)
	seats := testdb.QueryOne[[]int64](t, pool, `SELECT array_agg(id ORDER BY id) FROM seats WHERE event_id = $1`, eventID)
	require.Len(t, seats, 500)

	holdID, cents := buy(t, pool, eventID, seats[:2])
	capture(t, payments.URL, holdID, pool, cents)

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "summary.json"), []byte(metrics), 0o600))
	report := func(seat int64) (string, error) {
		line := fmt.Sprintf(`{"shopper":1,"outcome":"confirmed","hold_id":"%s","seat_ids":[%d,%d],"waited":true}`, holdID, seats[0], seat)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shoppers.jsonl"), []byte(line+"\n"), 0o600))
		var out bytes.Buffer
		err := execute(t.Context(), []string{"check", eventID.String(), "1", dir}, getenv, &out)
		return out.String(), err
	}

	text, err := report(seats[1])
	require.NoError(t, err, text)
	require.Contains(t, text, "2 of 500 seats")
	require.Contains(t, text, "21.5")
	require.Contains(t, text, "123.4")
	require.Contains(t, text, "a test machine")
	require.Contains(t, text, "abc1234")
	require.NotContains(t, text, "FAIL")

	text, err = report(seats[2]) // the shopper was told about another seat
	require.ErrorIs(t, err, errFailed)
	require.Contains(t, text, "FAIL")
}

// buy writes what a finished purchase leaves in the database.
func buy(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID, seats []int64) (holdID uuid.UUID, cents int64) {
	t.Helper()
	user := testdb.NewUsers(t, pool, 1)[0]
	cents = testdb.QueryOne[int64](t, pool, `
		SELECT sum(sec.price_cents)::bigint FROM seats s JOIN sections sec ON sec.id = s.section_id WHERE s.id = ANY($1)`, seats)
	holdID = testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
		VALUES ($1, $2, 'booked', $3, now()) RETURNING id`, eventID, user, cents)
	testdb.Exec(t, pool, `INSERT INTO seat_claims (hold_id, seat_id) SELECT $1, unnest($2::bigint[])`, holdID, seats)
	testdb.Exec(t, pool, `INSERT INTO payments (hold_id, amount_cents, currency, status) VALUES ($1, $2, 'usd', 'captured')`, holdID, cents)
	bookingID := testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO bookings (hold_id, event_id, user_id, status, total_cents)
		VALUES ($1, $2, $3, 'confirmed', $4) RETURNING id`, holdID, eventID, user, cents)
	testdb.Exec(t, pool, `INSERT INTO booking_seats (seat_id, booking_id) SELECT unnest($2::bigint[]), $1`, bookingID, seats)
	testdb.Exec(t, pool, `INSERT INTO tickets (booking_id, seat_id) SELECT $1, unnest($2::bigint[])`, bookingID, seats)
	return holdID, cents
}

// capture takes the money for it at fakepay.
func capture(t *testing.T, base string, holdID uuid.UUID, pool *pgxpool.Pool, cents int64) {
	t.Helper()
	call := func(path string, form url.Values) string {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+path, strings.NewReader(form.Encode()))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer sk_test_unused")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		var pi struct{ ID string }
		require.NoError(t, json.NewDecoder(res.Body).Decode(&pi))
		return pi.ID
	}
	id := call("/v1/payment_intents", url.Values{"amount": {fmt.Sprint(cents)}, "currency": {"usd"}, "capture_method": {"manual"}})
	call("/v1/payment_intents/"+id+"/confirm", url.Values{"payment_method": {"pm_card_visa"}})
	call("/v1/payment_intents/"+id+"/capture", nil)
	testdb.Exec(t, pool, `UPDATE payments SET provider_ref = $2 WHERE hold_id = $1`, holdID, id)
}
