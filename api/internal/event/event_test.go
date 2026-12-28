package event_test

import (
	"context"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func TestSeatMapOfTheSeededEvent(t *testing.T) {
	pool := testdb.Pool(t)
	seed, err := os.ReadFile("../../db/seed.sql")
	require.NoError(t, err)
	for range 2 { // The second run must change nothing.
		_, err = pool.Exec(t.Context(), string(seed))
		require.NoError(t, err)
	}

	m, err := event.NewService(pool).SeatMap(t.Context(),
		uuid.MustParse("00000000-0000-4000-8000-000000000001"))
	require.NoError(t, err)

	type section struct {
		name        string
		price       int64
		rows, seats int
	}
	var got []section
	ids := map[int64]bool{}
	for _, s := range m.Sections {
		sum := section{name: s.Name, price: s.PriceCents, rows: len(s.Rows)}
		for _, r := range s.Rows {
			for i, seat := range r.Seats {
				require.EqualValues(t, i+1, seat.Number)
				require.Equal(t, "available", seat.State)
				ids[seat.ID] = true
			}
			sum.seats += len(r.Seats)
		}
		got = append(got, sum)
	}
	require.Equal(t, []section{
		{"Floor", 12000, 10, 200},
		{"Lower", 8000, 10, 200},
		{"Balcony", 4500, 5, 100},
	}, got)
	require.Len(t, ids, 500)
}

func TestSeatMapShowsTheStateOfEachSeat(t *testing.T) {
	pool := testdb.Pool(t)
	eventID := newEvent(t, pool)
	sectionID := newSection(t, pool, eventID)
	soon, past := time.Now().Add(time.Minute), time.Now().Add(-time.Second)

	cases := []struct {
		holdStatus string // empty means nobody ever held the seat
		expiresAt  time.Time
		want       string
	}{
		{"", soon, "available"},
		{"active", soon, "held"},
		{"paying", soon, "held"},
		{"active", past, "available"}, // expired, not swept yet
		{"booked", past, "sold"},      // a sold seat stays sold after the hold's expiry
		{"released", soon, "available"},
		{"expired", past, "available"},
	}
	for i, c := range cases {
		seatID := newSeat(t, pool, eventID, sectionID, "A", i+1)
		if c.holdStatus != "" {
			claimSeat(t, pool, eventID, seatID, c.holdStatus, c.expiresAt)
		}
	}

	m, err := event.NewService(pool).SeatMap(t.Context(), eventID)
	require.NoError(t, err)
	require.Len(t, m.Sections, 1)
	require.Len(t, m.Sections[0].Rows, 1)
	seats := m.Sections[0].Rows[0].Seats
	require.Len(t, seats, len(cases))
	for i, c := range cases {
		require.Equal(t, c.want, seats[i].State, "seat with hold status %q", c.holdStatus)
	}
}

func TestSeatMapPutsRowAAAfterRowZ(t *testing.T) {
	pool := testdb.Pool(t)
	eventID := newEvent(t, pool)
	sectionID := newSection(t, pool, eventID)
	for _, row := range []string{"AA", "Z", "B"} {
		newSeat(t, pool, eventID, sectionID, row, 1)
	}

	m, err := event.NewService(pool).SeatMap(t.Context(), eventID)
	require.NoError(t, err)
	require.Len(t, m.Sections, 1)
	var labels []string
	for _, r := range m.Sections[0].Rows {
		labels = append(labels, r.Label)
	}
	require.Equal(t, []string{"B", "Z", "AA"}, labels)
}

func TestSeatMapOfAnEventWithoutSeatsIsEmptyNotNil(t *testing.T) {
	pool := testdb.Pool(t)
	m, err := event.NewService(pool).SeatMap(t.Context(), newEvent(t, pool))
	require.NoError(t, err)
	require.NotNil(t, m.Sections, "nil would become null in JSON")
	require.Empty(t, m.Sections)
}

func TestSeatMapOfAnUnknownEvent(t *testing.T) {
	_, err := event.NewService(testdb.Pool(t)).SeatMap(t.Context(), uuid.New())
	require.ErrorIs(t, err, event.ErrNotFound)
}

func newEvent(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	titleID, venueID := testdb.NewTitleAndVenue(t, pool)
	return insert[uuid.UUID](t, pool, `
		INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
		VALUES ($1, $2, now() + interval '1 day', now(), now(), 100) RETURNING id`, titleID, venueID)
}

func newSection(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID) int64 {
	t.Helper()
	return insert[int64](t, pool, `
		INSERT INTO sections (event_id, name, price_cents, position)
		VALUES ($1, 'Floor', 5000, 1) RETURNING id`, eventID)
}

func newSeat(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID, sectionID int64, row string, number int) int64 {
	t.Helper()
	return insert[int64](t, pool, `
		INSERT INTO seats (event_id, section_id, row_label, seat_number)
		VALUES ($1, $2, $3, $4) RETURNING id`, eventID, sectionID, row, number)
}

func claimSeat(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID, seatID int64, status string, expiresAt time.Time) {
	t.Helper()
	userID := insert[uuid.UUID](t, pool,
		`INSERT INTO users (email) VALUES ($1) RETURNING id`, uuid.New().String()+"@example.com")
	holdID := insert[uuid.UUID](t, pool, `
		INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
		VALUES ($1, $2, $3, 5000, $4) RETURNING id`, eventID, userID, status, expiresAt)
	_, err := pool.Exec(t.Context(),
		`INSERT INTO seat_claims (hold_id, seat_id, live) VALUES ($1, $2, $3)`,
		holdID, seatID, status == "active" || status == "paying" || status == "booked")
	require.NoError(t, err)
}

// insert runs an INSERT ... RETURNING id. T is the type of the id.
func insert[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var id T
	require.NoError(t, pool.QueryRow(context.Background(), sql, args...).Scan(&id))
	return id
}

func TestGetAndListEvents(t *testing.T) {
	pool := testdb.OwnPool(t)
	events := event.NewService(pool)
	none, err := events.List(t.Context())
	require.NoError(t, err)
	require.NotNil(t, none, "nil would become null in JSON")
	require.Empty(t, none)

	sharedTitle, _ := testdb.NewTitleAndVenue(t, pool)
	later, sooner := newEvent(t, pool), newEvent(t, pool)
	_, err = pool.Exec(t.Context(), `UPDATE events SET starts_at = starts_at + interval '1 day' WHERE id = $1`, later)
	require.NoError(t, err)

	all, err := events.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 2)
	require.Equal(t, sooner, all[0].ID)
	require.Equal(t, later, all[1].ID)

	one, err := events.Get(t.Context(), later)
	require.NoError(t, err)
	require.Equal(t, all[1], one)
	require.Equal(t, time.UTC, one.StartsAt.Location())
	require.Equal(t, "Test", one.Name, "from its title")
	require.Equal(t, "Hall", one.Venue)
	require.Equal(t, "Mumbai", one.City)
	require.Equal(t, sharedTitle, one.TitleID)

	_, err = events.Get(t.Context(), uuid.New())
	require.ErrorIs(t, err, event.ErrNotFound)
}
