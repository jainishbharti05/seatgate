package main

import (
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
)

var holdA, holdB = uuid.New(), uuid.New()

// cleanRun is a run of 4 shoppers in which nothing went wrong. Each test
// changes one thing in it that the check must notice.
func cleanRun() run {
	return run{
		users: 4,
		shoppers: []shopper{
			{Shopper: 1, Outcome: "confirmed", HoldID: holdA, SeatIDs: []int64{1, 2}},
			{Shopper: 2, Outcome: "confirmed", HoldID: holdB, SeatIDs: []int64{3}},
			{Shopper: 3, Outcome: "walked_away"},
			{Shopper: 4, Outcome: "no_seats"},
		},
		bookings: []booking{
			{HoldID: holdA, SeatIDs: []int64{1, 2}, TotalCents: 10000, ProviderRef: "pi_a"},
			{HoldID: holdB, SeatIDs: []int64{3}, TotalCents: 5000, ProviderRef: "pi_b"},
		},
		captured:       map[string]int64{"pi_a": 10000, "pi_b": 5000},
		admitPerMinute: 60,
		live:           liveReport{Compared: 1},
	}
}

func TestCheckAcceptsACleanRun(t *testing.T) {
	for _, r := range check(cleanRun()) {
		require.Empty(t, r.problems, r.name)
	}
}

func TestTheRateAllowsTheFirstSecondAtOnce(t *testing.T) {
	r := cleanRun()
	r.hasLobby = true
	for i := range r.shoppers {
		r.shoppers[i].AdmittedUntil = time.Unix(int64(1000+max(0, i-1)), 0)
		r.shoppers[i].Waited = true
	}
	for _, r := range check(r) {
		require.Empty(t, r.problems, r.name)
	}
}

func TestCheckNoticesProblems(t *testing.T) {
	cases := map[string]struct {
		change func(*run)
		check  string // the one that must fail
	}{
		"two shoppers were told they have the same seat": {func(r *run) {
			r.shoppers[1].SeatIDs = []int64{2}
			r.bookings[1].SeatIDs = []int64{2}
		}, checkSoldTwice},
		"a confirmed shopper has no booking": {func(r *run) {
			r.bookings = r.bookings[:1]
			delete(r.captured, "pi_b")
		}, checkBookings},
		"a booking that no shopper was told about": {func(r *run) {
			r.shoppers[1].Outcome = "gave_up"
		}, checkBookings},
		"a booking has other seats than the shopper was told": {func(r *run) {
			r.bookings[1].SeatIDs = []int64{4}
		}, checkBookings},
		"a booking without money": {func(r *run) {
			delete(r.captured, "pi_b")
		}, checkCaptures},
		"money without a booking": {func(r *run) {
			r.captured["pi_c"] = 5000
		}, checkCaptures},
		"the wrong amount": {func(r *run) {
			r.captured["pi_b"] = 4999
		}, checkCaptures},
		"an audit query found something": {func(r *run) {
			r.audits = []audit{{"Seats sold twice", 1}}
		}, checkAudits},
		"an abandoned hold lived too long": {func(r *run) {
			r.shoppers[2].Late = true
		}, checkExpiry},
		"payments that never finish": {func(r *run) {
			r.unfinished = 1
		}, checkFinished},
		"people were let in too fast": {func(r *run) {
			for i := range r.shoppers { // 1 at once and 1 per second are allowed
				r.shoppers[i].AdmittedUntil = time.Unix(int64(1000+i/2), 0)
			}
		}, checkRate},
		"an open page shows the wrong seats": {func(r *run) {
			r.live.Wrong = 1
		}, checkLive},
		"no page was open": {func(r *run) {
			r.live.Compared = 0
		}, checkLive},
		"nobody had to wait in a sale with a lobby": {func(r *run) {
			r.hasLobby = true
		}, checkReports},
		"too many server errors": {func(r *run) {
			r.serverErrors = 0.001
		}, checkErrors},
		// Without these two, a broken script would look like a perfect sale.
		"a shopper who never reported": {func(r *run) {
			r.shoppers = r.shoppers[:3]
		}, checkReports},
		"nothing was sold": {func(r *run) {
			r.shoppers[0].Outcome, r.shoppers[1].Outcome = "no_seats", "no_seats"
			r.bookings, r.captured = nil, nil
		}, checkReports},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := cleanRun()
			c.change(&r)
			var failed []string
			for _, result := range check(r) {
				if len(result.problems) > 0 {
					failed = append(failed, result.name)
				}
			}
			require.Equal(t, []string{c.check}, failed)
		})
	}
}

func TestReadShoppers(t *testing.T) {
	shoppers, err := readShoppers(strings.NewReader(
		`{"shopper":1,"outcome":"confirmed","hold_id":"` + holdA.String() + `","seat_ids":[1,2]}` + "\n" +
			`{"shopper":2,"outcome":"walked_away","late":true}` + "\n"))
	require.NoError(t, err)
	require.Equal(t, []shopper{
		{Shopper: 1, Outcome: "confirmed", HoldID: holdA, SeatIDs: []int64{1, 2}},
		{Shopper: 2, Outcome: "walked_away", Late: true},
	}, shoppers)

	_, err = readShoppers(strings.NewReader("TypeError: x is not a function\n"))
	require.ErrorContains(t, err, "line 1")
}
