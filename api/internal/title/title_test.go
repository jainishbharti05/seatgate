package title_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/title"
)

func newTitle(t *testing.T, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	return testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO titles (name, category, description, languages, duration_minutes, min_age)
		VALUES ($1, 'movie', 'A film.', '{Hindi,English}', 126, 7) RETURNING id`, name)
}

func newVenue(t *testing.T, pool *pgxpool.Pool, name, city string) uuid.UUID {
	t.Helper()
	return testdb.QueryOne[uuid.UUID](t, pool,
		`INSERT INTO venues (name, city, address) VALUES ($1, $2, '1 Long Road') RETURNING id`, name, city)
}

func newShowtime(t *testing.T, pool *pgxpool.Pool, titleID, venueID uuid.UUID, startsAt time.Time) uuid.UUID {
	t.Helper()
	eventID := testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
		VALUES ($1, $2, $3, $3::timestamptz - interval '2 days', $3::timestamptz - interval '1 day', 100) RETURNING id`,
		titleID, venueID, startsAt)
	testdb.Exec(t, pool, `
		WITH parts AS (
			INSERT INTO sections (event_id, name, price_cents, position)
			VALUES ($1, 'Floor', 5000, 1), ($1, 'Balcony', 3000, 2) RETURNING id, event_id
		)
		INSERT INTO seats (event_id, section_id, row_label, seat_number)
		SELECT event_id, id, 'A', n FROM parts, generate_series(1, 10) n`, eventID)
	return eventID
}

// take gives seats that are still free to someone, as a sale or as a hold.
func take(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID, seats int, status string) {
	t.Helper()
	testdb.Exec(t, pool, `
		WITH hold AS (
			INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
			VALUES ($1, $2, $3, 5000, now() + interval '1 hour') RETURNING id
		)
		INSERT INTO seat_claims (hold_id, seat_id)
		SELECT hold.id, s.id FROM hold, seats s
		WHERE s.event_id = $1 AND NOT EXISTS (SELECT 1 FROM seat_claims c WHERE c.seat_id = s.id AND c.live)
		ORDER BY s.id LIMIT $4`, eventID, testdb.NewUsers(t, pool, 1)[0], status, seats)
}

func TestOneTitleShowsSeveralTimesAndVenues(t *testing.T) {
	pool := testdb.OwnPool(t)
	film, other := newTitle(t, pool, "A Slow Train North"), newTitle(t, pool, "Night Swim")
	regent, seaside, capital := newVenue(t, pool, "Regent", "Mumbai"), newVenue(t, pool, "Seaside", "Mumbai"), newVenue(t, pool, "Capital", "Delhi")
	soon := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	seasideFirst := newShowtime(t, pool, film, seaside, soon)
	regentLate := newShowtime(t, pool, film, regent, soon.Add(24*time.Hour))
	regentEarly := newShowtime(t, pool, film, regent, soon)
	capitalFirst := newShowtime(t, pool, film, capital, soon)
	newShowtime(t, pool, film, regent, time.Now().Add(-time.Minute)) // it has begun
	newShowtime(t, pool, other, regent, soon)

	got, err := title.NewService(pool).Get(t.Context(), film)
	require.NoError(t, err)
	minutes, age := int32(126), int32(7)
	require.Equal(t, title.Title{
		ID: film, Name: "A Slow Train North", Category: "movie", Description: "A film.",
		Languages: []string{"Hindi", "English"}, DurationMinutes: &minutes, MinAge: &age,
	}, got.Title)

	type place struct {
		name, city string
		showtimes  []uuid.UUID
	}
	var places []place
	for _, v := range got.Venues {
		p := place{name: v.Name, city: v.City}
		for _, s := range v.Showtimes {
			p.showtimes = append(p.showtimes, s.EventID)
		}
		require.Equal(t, "1 Long Road", v.Address)
		places = append(places, p)
	}
	require.Equal(t, []place{
		{"Capital", "Delhi", []uuid.UUID{capitalFirst}},
		{"Regent", "Mumbai", []uuid.UUID{regentEarly, regentLate}},
		{"Seaside", "Mumbai", []uuid.UUID{seasideFirst}},
	}, places)
	first := got.Venues[0].Showtimes[0]
	require.True(t, first.StartsAt.Equal(soon))
	require.True(t, first.SaleStartsAt.Equal(soon.Add(-24*time.Hour)))
	require.Equal(t, time.UTC, first.StartsAt.Location())
	require.EqualValues(t, 3000, first.FromCents, "the cheaper section")
	require.Equal(t, "Asia/Kolkata", got.Venues[0].TimeZone)
}

func TestLabelsFollowWhatIsSoldAndNotWhatIsHeld(t *testing.T) {
	pool := testdb.OwnPool(t)
	film := newTitle(t, pool, "A Slow Train North")
	eventID := newShowtime(t, pool, film, newVenue(t, pool, "Regent", "Mumbai"), time.Now().Add(time.Hour))
	titles := title.NewService(pool)
	for _, step := range []struct {
		status string
		seats  int // of 20
		want   title.Availability
	}{
		{"active", 1, title.Available},
		{"booked", 9, title.Available},
		{"booked", 1, title.FillingFast}, // 10
		{"booked", 6, title.FillingFast}, // 16
		{"booked", 1, title.AlmostFull},  // 17
		{"booked", 2, title.AlmostFull},  // 19, and the last one is held
	} {
		take(t, pool, eventID, step.seats, step.status)
		titles.Expire()
		list, err := titles.List(t.Context())
		require.NoError(t, err)
		require.Equal(t, step.want, list[0].Showtimes[0].Availability)
		got, err := titles.Get(t.Context(), film)
		require.NoError(t, err)
		require.Equal(t, step.want, got.Venues[0].Showtimes[0].Availability)
	}
	testdb.Exec(t, pool, `UPDATE holds SET status = 'booked'`)
	titles.Expire()
	list, err := titles.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, title.SoldOut, list[0].Showtimes[0].Availability)
}

// The home page is the first page everyone opens, so it must not cost Postgres
// more when more people come.
func TestTheListIsReadOnceForEveryone(t *testing.T) {
	pool := testdb.OwnPool(t)
	hall := newVenue(t, pool, "Hall", "Mumbai")
	newShowtime(t, pool, newTitle(t, pool, "First"), hall, time.Now().Add(time.Hour))
	titles := title.NewService(pool)

	var visitors sync.WaitGroup
	for range 50 {
		visitors.Go(func() {
			list, err := titles.List(t.Context())
			assert.NoError(t, err)
			assert.Len(t, list, 1)
		})
	}
	visitors.Wait()

	second := newTitle(t, pool, "Second")
	newShowtime(t, pool, second, hall, time.Now().Add(time.Hour))
	list, err := titles.List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1, "still from memory")
	got, err := titles.Get(t.Context(), second)
	require.NoError(t, err)
	require.Equal(t, title.Available, got.Venues[0].Showtimes[0].Availability, "its own page knows it already")
	titles.Expire()
	list, err = titles.List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 2)
}

func TestAnOldListIsBetterThanNone(t *testing.T) {
	pool := testdb.OwnPool(t)
	newShowtime(t, pool, newTitle(t, pool, "First"), newVenue(t, pool, "Hall", "Mumbai"), time.Now().Add(time.Hour))
	// Someone who leaves at once doesn't spoil the list for the others.
	titles := title.NewService(pool)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	list, err := titles.List(gone)
	require.NoError(t, err)
	require.Len(t, list, 1)

	pool.Close()
	titles.Expire()
	list, err = titles.List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1)
	_, err = title.NewService(pool).List(t.Context())
	require.Error(t, err, "one that never had a list says so")
}

func TestATitleWithoutShowtimesHasNoVenuesAndIsNotListed(t *testing.T) {
	pool := testdb.OwnPool(t)
	titles := title.NewService(pool)
	list, err := titles.List(t.Context())
	require.NoError(t, err)
	require.NotNil(t, list, "nil would become null in JSON")
	require.Empty(t, list)

	over, hall := newTitle(t, pool, "Over"), newVenue(t, pool, "Hall", "Mumbai")
	newShowtime(t, pool, over, hall, time.Now().Add(-time.Hour))
	list, err = titles.List(t.Context())
	require.NoError(t, err)
	require.Empty(t, list)
	got, err := titles.Get(t.Context(), over)
	require.NoError(t, err, "a link to it still works")
	require.NotNil(t, got.Venues)
	require.Empty(t, got.Venues)

	_, err = titles.Get(t.Context(), uuid.New())
	require.ErrorIs(t, err, title.ErrNotFound)
}

func TestTitlesAreListedOnceAndSoonestFirst(t *testing.T) {
	pool := testdb.OwnPool(t)
	later, sooner, hall := newTitle(t, pool, "Later"), newTitle(t, pool, "Sooner"), newVenue(t, pool, "Hall", "Mumbai")
	for _, day := range []time.Duration{2, 3} {
		newShowtime(t, pool, later, hall, time.Now().Add(day*24*time.Hour))
	}
	newShowtime(t, pool, sooner, hall, time.Now().Add(24*time.Hour))
	newShowtime(t, pool, sooner, hall, time.Now().Add(96*time.Hour))
	list, err := title.NewService(pool).List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, sooner, list[0].ID)
	require.Equal(t, later, list[1].ID)
	require.Len(t, list[0].Showtimes, 2)
	require.True(t, list[0].Showtimes[0].StartsAt.Before(list[0].Showtimes[1].StartsAt))
	require.Equal(t, "Mumbai", list[0].Showtimes[0].City)
}

func TestTheSampleDataFillsSeveralCitiesAndCanBeAddedAgain(t *testing.T) {
	pool := testdb.OwnPool(t)
	seed, err := os.ReadFile("../../db/seed.sql")
	require.NoError(t, err)
	counts := func() [6]int {
		var n [6]int
		for i, table := range []string{"titles", "venues", "events", "seats", "holds", "booking_seats"} {
			n[i] = testdb.QueryOne[int](t, pool, "SELECT count(*) FROM "+table)
		}
		return n
	}
	testdb.Exec(t, pool, string(seed))
	first := counts()
	// Imported films can have the name of a sample, also of one that isn't a film.
	testdb.Exec(t, pool, `
		INSERT INTO titles (name, category, tmdb_id) VALUES ('Night Swim', 'movie', 1), ('A Slow Train North', 'movie', 2)`)
	first[0] += 2
	testdb.Exec(t, pool, string(seed))
	require.Equal(t, first, counts(), "the second run changes nothing")

	require.Equal(t, 5, testdb.QueryOne[int](t, pool, `SELECT count(DISTINCT category) FROM titles`))
	require.GreaterOrEqual(t, testdb.QueryOne[int](t, pool, `SELECT count(DISTINCT city) FROM venues`), 3)
	require.Zero(t, testdb.QueryOne[int](t, pool, `
		SELECT count(*) FROM events e WHERE NOT EXISTS (SELECT 1 FROM seats s WHERE s.event_id = e.id)`))
	require.Positive(t, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM events WHERE sale_starts_at > now()`), "something is coming soon")
	// The worker visits every open sale several times a second.
	require.LessOrEqual(t, first[2], 100)

	titles := title.NewService(pool)
	list, err := titles.List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, first[0]-2, "every title has a showtime to come")
	several, labels := 0, map[title.Availability]int{}
	for _, item := range list {
		require.NotEmpty(t, item.Artwork)
		for _, s := range item.Showtimes {
			labels[s.Availability]++
		}
		got, err := titles.Get(t.Context(), item.ID)
		require.NoError(t, err)
		if len(got.Venues) > 1 && len(got.Venues[0].Showtimes) > 1 {
			several++
		}
	}
	require.Positive(t, several, "a title with several venues and times")
	require.Len(t, labels, 4, "an example of each label")
	testdb.RequireCleanAudits(t, pool)
}
