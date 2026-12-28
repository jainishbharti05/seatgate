package title_test

import (
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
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
	return testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
		VALUES ($1, $2, $3, $3::timestamptz - interval '2 days', $3::timestamptz - interval '1 day', 100) RETURNING id`,
		titleID, venueID, startsAt)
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
	minutes := int32(126)
	require.Equal(t, title.Title{
		ID: film, Name: "A Slow Train North", Category: "movie", Description: "A film.",
		Languages: []string{"Hindi", "English"}, DurationMinutes: &minutes, MinAge: 7,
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
}

func TestTheSampleDataFillsSeveralCitiesAndCanBeAddedAgain(t *testing.T) {
	pool := testdb.OwnPool(t)
	seed, err := os.ReadFile("../../db/seed.sql")
	require.NoError(t, err)
	counts := func() [4]int {
		var n [4]int
		for i, table := range []string{"titles", "venues", "events", "seats"} {
			n[i] = testdb.QueryOne[int](t, pool, "SELECT count(*) FROM "+table)
		}
		return n
	}
	testdb.Exec(t, pool, string(seed))
	first := counts()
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
	require.Len(t, list, first[0], "every title has a showtime to come")
	several := 0
	for _, item := range list {
		got, err := titles.Get(t.Context(), item.ID)
		require.NoError(t, err)
		if len(got.Venues) > 1 && len(got.Venues[0].Showtimes) > 1 {
			several++
		}
	}
	require.Positive(t, several, "a title with several venues and times")
}
