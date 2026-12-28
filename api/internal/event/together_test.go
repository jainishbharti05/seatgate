package event_test

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

// hall makes a section from pictures of its rows, the front one first: a dot is
// a free seat, an x a taken one and a space a gap without a seat. Ids count
// from 1.
func hall(rows ...string) []event.Section {
	section := event.Section{ID: 1}
	id := int64(0)
	for _, picture := range rows {
		var row event.Row
		for i, c := range picture {
			if c == ' ' {
				continue
			}
			id++
			state := "available"
			if c == 'x' {
				state = "held"
			}
			row.Seats = append(row.Seats, event.Seat{ID: id, Number: int32(i + 1), State: state})
		}
		section.Rows = append(section.Rows, row)
	}
	return []event.Section{section}
}

func TestTogetherPrefersTheMiddleAndTheFront(t *testing.T) {
	cases := map[string]struct {
		sections []event.Section
		count    int
		best     []int64
	}{
		"the middle of the front row":        {hall("..........", ".........."), 2, []int64{5, 6}},
		"one seat":                           {hall("....."), 1, []int64{3}},
		"a little to the side is fine":       {hall("....x.....", ".........."), 2, []int64{6, 7}},
		"rather a row back than at the wall": {hall("..xxxxxx..", ".........."), 2, []int64{15, 16}},
		"taken seats in between don't count": {hall("..x..", "x...x"), 3, []int64{7, 8, 9}},
		"neither does a gap without a seat":  {hall(".. ..", "....x"), 3, []int64{6, 7, 8}},
		"a whole row":                        {hall("...x", "...."), 4, []int64{5, 6, 7, 8}},
		"the next section is further back":   {append(hall("xx"), event.Section{ID: 2, Rows: []event.Row{{Seats: []event.Seat{{ID: 9, Number: 1, State: "available"}}}}}), 1, []int64{9}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			groups := event.Together(c.sections, c.count)
			require.NotEmpty(t, groups)
			require.Equal(t, c.best, groups[0])
		})
	}
}

func TestTogetherFindsNothingWhenNoRowHasEnough(t *testing.T) {
	require.Empty(t, event.Together(hall("..x..", "xxxxx", ".x.x."), 3))
	require.Empty(t, event.Together(nil, 1))
}

// People who ask at the same moment should not all want the same seats, so the
// groups must not share any.
func TestTogetherGivesAFewGroupsThatDoNotOverlap(t *testing.T) {
	groups := event.Together(hall("....................", "....................", "...................."), 4)
	require.Len(t, groups, 5)
	seen := map[int64]bool{}
	for _, group := range groups {
		require.Len(t, group, 4)
		for i, id := range group {
			require.False(t, seen[id], "seat %d is in two groups", id)
			seen[id] = true
			require.Equal(t, group[0]+int64(i), id, "not side by side")
		}
	}
}

func TestSeatsTogetherReadsWhatIsFreeNow(t *testing.T) {
	pool := testdb.Pool(t)
	events := event.NewService(pool)
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 5)
	testdb.SellSeat(t, pool, eventID, seats[1])

	groups, err := events.SeatsTogether(t.Context(), eventID, 3, 0)
	require.NoError(t, err)
	require.Equal(t, [][]int64{seats[2:]}, groups)

	groups, err = events.SeatsTogether(t.Context(), eventID, 4, 0)
	require.NoError(t, err)
	require.NotNil(t, groups, "nil would become null in JSON")
	require.Empty(t, groups)

	_, err = events.SeatsTogether(t.Context(), uuid.New(), 2, 0)
	require.ErrorIs(t, err, event.ErrNotFound)
}

func TestSeatsTogetherInOneSection(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 5)
	balcony := testdb.QueryOne[int64](t, pool,
		`INSERT INTO sections (event_id, name, price_cents, position) VALUES ($1, 'Balcony', 3000, 2) RETURNING id`, eventID)
	seat := newSeat(t, pool, eventID, balcony, "A", 1)

	groups, err := event.NewService(pool).SeatsTogether(t.Context(), eventID, 1, balcony)
	require.NoError(t, err)
	require.Equal(t, [][]int64{{seat}}, groups)
}

// Otherwise a crowd would be sent to the same seats.
func TestSeatsTogetherVariesWhichGroupComesFirst(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 10)
	first := map[int64]bool{}
	for range 60 { // with 5 groups, the chance to see only one is below 1 in 10^40
		groups, err := event.NewService(pool).SeatsTogether(t.Context(), eventID, 2, 0)
		require.NoError(t, err)
		first[groups[0][0]] = true
	}
	require.Greater(t, len(first), 1)
}
