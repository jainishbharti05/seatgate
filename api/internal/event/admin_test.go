package event_test

import (
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func plan() event.New {
	rate := int32(60)
	return event.New{
		ID: uuid.New(), Name: " Opening Night ", Category: "theatre", Venue: "Main Hall", City: " Pune ",
		StartsAt: time.Now().Add(48 * time.Hour), SaleStartsAt: time.Now().Add(time.Hour),
		AdmitPerMinute: &rate,
		Sections: []event.NewSection{
			{Name: "Stalls", PriceCents: 12050, Rows: 28, SeatsPerRow: 3},
			{Name: "Balcony", PriceCents: 4500, Rows: 1, SeatsPerRow: 2},
		},
	}
}

func TestCreateMakesTheEventAndItsSeats(t *testing.T) {
	events := event.NewService(testdb.Pool(t))
	p := plan()
	e, created, err := events.Create(t.Context(), p)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, p.ID, e.ID)
	require.Equal(t, "Opening Night", e.Name)
	require.Equal(t, "Main Hall", e.Venue)
	require.Equal(t, "Pune", e.City)
	require.EqualValues(t, 60, e.AdmitPerMinute)
	require.WithinDuration(t, p.StartsAt, e.StartsAt, time.Millisecond)
	require.Equal(t, 5*time.Minute, e.SaleStartsAt.Sub(e.LobbyOpensAt), "the default")
	stored, err := events.Get(t.Context(), p.ID)
	require.NoError(t, err)
	require.Equal(t, e, stored)

	m, err := events.SeatMap(t.Context(), p.ID)
	require.NoError(t, err)
	require.Len(t, m.Sections, 2)
	stalls, balcony := m.Sections[0], m.Sections[1]
	require.Equal(t, "Stalls", stalls.Name)
	require.EqualValues(t, 12050, stalls.PriceCents)
	require.Len(t, stalls.Rows, 28)
	for i, label := range map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB"} {
		require.Equal(t, label, stalls.Rows[i].Label)
	}
	for _, row := range stalls.Rows {
		require.Len(t, row.Seats, 3)
	}
	require.Equal(t, "Balcony", balcony.Name)
	require.Len(t, balcony.Rows, 1)
	require.Len(t, balcony.Rows[0].Seats, 2)
}

func TestEventsOfOneTitleShareItAndItsVenues(t *testing.T) {
	pool := testdb.OwnPool(t)
	events := event.NewService(pool)
	create := func(change func(*event.New)) event.Event {
		p := plan()
		change(&p)
		e, created, err := events.Create(t.Context(), p)
		require.NoError(t, err)
		require.True(t, created)
		return e
	}
	first := create(func(*event.New) {})
	again := create(func(p *event.New) { p.Name, p.Venue, p.City = "OPENING night", "main hall", "pune" })
	require.Equal(t, first.TitleID, again.TitleID)
	require.Equal(t, "Opening Night", again.Name, "the title keeps its first spelling")
	require.Equal(t, "Main Hall", again.Venue)

	film := create(func(p *event.New) { p.Category = "movie" })
	require.NotEqual(t, first.TitleID, film.TitleID, "a play and a film can have the same name")
	require.Equal(t, 1, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM venues`))
	elsewhere := create(func(p *event.New) { p.City = "Delhi" })
	require.Equal(t, "Delhi", elsewhere.City)
	require.Equal(t, first.TitleID, elsewhere.TitleID)

	// The same event sent again, after someone changed the form, adds nothing.
	repeated := plan()
	repeated.ID, repeated.Name, repeated.Venue = first.ID, "Something else", "Somewhere else"
	e, created, err := events.Create(t.Context(), repeated)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, first, e)
	require.Equal(t, 2, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM titles`))
	require.Equal(t, 2, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM venues`))
}

func TestDetailsDescribeOnlyNewTitlesAndVenues(t *testing.T) {
	pool := testdb.OwnPool(t)
	events := event.NewService(pool)
	p, minutes := plan(), int32(95)
	p.Description, p.Languages, p.DurationMinutes, p.MinAge = " A play. ", []string{"English", " Hindi "}, &minutes, 12
	p.Address, p.TimeZone = "1 Long Road", "Europe/Berlin"
	first, _, err := events.Create(t.Context(), p)
	require.NoError(t, err)
	require.Equal(t, "Europe/Berlin", first.TimeZone)
	require.Equal(t, "theatre", first.Category)

	again := plan()
	again.Description, again.Address, again.TimeZone = "Other words", "Other road", "Asia/Tokyo"
	second, _, err := events.Create(t.Context(), again)
	require.NoError(t, err)
	require.Equal(t, "Europe/Berlin", second.TimeZone)
	require.Equal(t, "A play. English,Hindi 95 12", testdb.QueryOne[string](t, pool,
		`SELECT concat_ws(' ', description, array_to_string(languages, ','), duration_minutes, min_age) FROM titles`))
	require.Equal(t, "1 Long Road", testdb.QueryOne[string](t, pool, `SELECT address FROM venues`))

	for want, change := range map[string]func(*event.New){
		"time zone": func(p *event.New) { p.TimeZone = "Mars/Base" },
		"Kolkata":   func(p *event.New) { p.TimeZone = "Local" },
		"length":    func(p *event.New) { p.DurationMinutes = new(int32(0)) },
		"age":       func(p *event.New) { p.MinAge = 22 },
		"languages": func(p *event.New) { p.Languages = []string{" "} },
		"address":   func(p *event.New) { p.Address = strings.Repeat("a", 201) },
	} {
		p := plan()
		change(&p)
		_, _, err := events.Create(t.Context(), p)
		require.ErrorAs(t, err, new(event.InvalidError))
		require.ErrorContains(t, err, want)
	}
}

func TestCreatingTheSameEventAtTheSameTimeMakesOne(t *testing.T) {
	events := event.NewService(testdb.Pool(t))
	p := plan()
	var mu sync.Mutex
	made := 0
	var requests sync.WaitGroup
	for range 10 {
		requests.Go(func() {
			e, created, err := events.Create(t.Context(), p)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || e.ID != p.ID {
				t.Errorf("got event %s and error %v", e.ID, err)
			}
			if created {
				made++
			}
		})
	}
	requests.Wait()
	require.Equal(t, 1, made)
	sales, err := events.Sales(t.Context(), p.ID)
	require.NoError(t, err)
	require.Equal(t, 28*3+2, sales.Seats.Available)
}

func TestCreateRefusesPlansThatCannotWork(t *testing.T) {
	events := event.NewService(testdb.Pool(t))
	rate := func(n int32) *int32 { return &n }
	at := func(d time.Duration) *time.Time { v := time.Now().Add(d); return &v }
	for name, change := range map[string]func(*event.New){
		"no id":                 func(p *event.New) { p.ID = uuid.UUID{} },
		"no name":               func(p *event.New) { p.Name = " " },
		"long name":             func(p *event.New) { p.Name = strings.Repeat("é", 201) },
		"name with a zero byte": func(p *event.New) { p.Name = "a\x00b" },
		"no venue":              func(p *event.New) { p.Venue = "" },
		"no city":               func(p *event.New) { p.City = " " },
		"no category":           func(p *event.New) { p.Category = "" },
		"unknown category":      func(p *event.New) { p.Category = "opera" },
		"no start":              func(p *event.New) { p.StartsAt = time.Time{} },
		"already over": func(p *event.New) {
			p.StartsAt = time.Now().Add(-time.Minute)
			p.SaleStartsAt = time.Now().Add(-time.Hour)
		},
		"far away":                func(p *event.New) { p.StartsAt = time.Now().AddDate(6, 0, 0) },
		"no sale":                 func(p *event.New) { p.SaleStartsAt = time.Time{} },
		"sale after the start":    func(p *event.New) { p.SaleStartsAt = p.StartsAt.Add(time.Second) },
		"sale at the start":       func(p *event.New) { p.SaleStartsAt = p.StartsAt },
		"lobby after the sale":    func(p *event.New) { p.LobbyOpensAt = at(2 * time.Hour) },
		"no rate":                 func(p *event.New) { p.AdmitPerMinute = nil },
		"negative rate":           func(p *event.New) { p.AdmitPerMinute = rate(-1) },
		"huge rate":               func(p *event.New) { p.AdmitPerMinute = rate(100_001) },
		"no sections":             func(p *event.New) { p.Sections = nil },
		"unnamed section":         func(p *event.New) { p.Sections[0].Name = "" },
		"two sections, one name":  func(p *event.New) { p.Sections[1].Name = " Stalls" },
		"price below the minimum": func(p *event.New) { p.Sections[0].PriceCents = 49 },
		"price above the maximum": func(p *event.New) { p.Sections[0].PriceCents = 10_000_001 },
		"no rows":                 func(p *event.New) { p.Sections[0].Rows = 0 },
		"51 rows":                 func(p *event.New) { p.Sections[0].Rows = 51 },
		"no seats":                func(p *event.New) { p.Sections[0].SeatsPerRow = 0 },
		"51 seats per row":        func(p *event.New) { p.Sections[0].SeatsPerRow = 51 },
		"5,001 seats": func(p *event.New) {
			p.Sections = []event.NewSection{{"A", 50, 50, 50}, {"B", 50, 50, 50}, {"C", 50, 1, 1}}
		},
		"21 sections": func(p *event.New) {
			p.Sections = nil
			for i := range 21 {
				p.Sections = append(p.Sections, event.NewSection{Name: string(rune('A' + i)), PriceCents: 50, Rows: 1, SeatsPerRow: 1})
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := plan()
			change(&p)
			_, _, err := events.Create(t.Context(), p)
			var invalid event.InvalidError
			require.ErrorAs(t, err, &invalid)
			_, err = events.Get(t.Context(), p.ID)
			require.ErrorIs(t, err, event.ErrNotFound)
		})
	}

	largest := plan()
	largest.Sections = []event.NewSection{{"A", 10_000_000, 50, 50}, {"B", 50, 50, 50}}
	_, created, err := events.Create(t.Context(), largest)
	require.NoError(t, err)
	require.True(t, created)
}

func TestSetRate(t *testing.T) {
	pool := testdb.Pool(t)
	events := event.NewService(pool)
	eventID := newEvent(t, pool)
	for _, rate := range []int32{0, 100_000, 250} {
		e, err := events.SetRate(t.Context(), eventID, rate)
		require.NoError(t, err)
		require.Equal(t, rate, e.AdmitPerMinute)
		stored, err := events.Get(t.Context(), eventID)
		require.NoError(t, err)
		require.Equal(t, e, stored)
	}
	for _, rate := range []int32{-1, 100_001} {
		_, err := events.SetRate(t.Context(), eventID, rate)
		var invalid event.InvalidError
		require.ErrorAs(t, err, &invalid)
	}
	_, err := events.SetRate(t.Context(), uuid.New(), 1)
	require.ErrorIs(t, err, event.ErrNotFound)
}

func TestSalesCountSeatsLikeTheSeatMapAndOnlyConfirmedMoney(t *testing.T) {
	pool := testdb.Pool(t)
	eventID := newEvent(t, pool)
	sectionID := newSection(t, pool, eventID)
	soon, past := time.Now().Add(time.Minute), time.Now().Add(-time.Second)
	for i, hold := range []struct {
		status    string
		expiresAt time.Time
		booking   string
	}{
		{"active", soon, ""}, {"paying", soon, ""}, {"active", past, ""}, {"released", soon, ""},
		{"booked", past, "confirmed"}, {"booked", past, "confirmed"}, {"booked", past, "pending_capture"},
	} {
		claimSeat(t, pool, eventID, newSeat(t, pool, eventID, sectionID, "A", i+1), hold.status, hold.expiresAt)
		if hold.booking != "" {
			testdb.Exec(t, pool, `
				INSERT INTO bookings (hold_id, event_id, user_id, status, total_cents)
				SELECT id, event_id, user_id, $2, total_cents FROM holds h
				WHERE event_id = $1 AND status = 'booked' AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.hold_id = h.id)`,
				eventID, hold.booking)
		}
	}

	events := event.NewService(pool)
	sales, err := events.Sales(t.Context(), eventID)
	require.NoError(t, err)
	require.Equal(t, event.Sales{
		AdmitPerMinute: 100, Seats: event.SeatCounts{Available: 2, Held: 2, Sold: 3}, RevenueCents: 10_000,
	}, sales)

	empty, err := events.Sales(t.Context(), newEvent(t, pool))
	require.NoError(t, err)
	require.Equal(t, event.Sales{AdmitPerMinute: 100}, empty)
	_, err = events.Sales(t.Context(), uuid.New())
	require.ErrorIs(t, err, event.ErrNotFound)
}
