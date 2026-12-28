package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"
	"uuid"
)

// maxServerErrors is the share of requests that may fail on our side.
const maxServerErrors = 0.001

// shopper is the one line that each k6 user writes when it leaves. It says
// what the user was told, which doesn't depend on any database constraint.
type shopper struct {
	Shopper int       `json:"shopper"`
	Outcome string    `json:"outcome"`
	HoldID  uuid.UUID `json:"hold_id"`
	SeatIDs []int64   `json:"seat_ids"`
	Late    bool      `json:"late"` // an abandoned hold was still open 1 second after its end
	// The time between being told that the booking is confirmed and asking to
	// cancel it. Until is zero for those who kept their seats.
	OwnedFrom  time.Time `json:"owned_from"`
	OwnedUntil time.Time `json:"owned_until"`
	// When the admission ends, which is a fixed time after it began.
	AdmittedUntil time.Time `json:"admitted_until"`
	Waited        bool      `json:"waited"` // was not let in at once
}

const (
	confirmed = "confirmed"
	canceled  = "booking_canceled" // confirmed first, and then canceled
)

// overlaps reports whether both had the seat at the same moment.
func (s shopper) overlaps(other shopper) bool {
	return (s.OwnedUntil.IsZero() || other.OwnedFrom.Before(s.OwnedUntil)) &&
		(other.OwnedUntil.IsZero() || s.OwnedFrom.Before(other.OwnedUntil))
}

func readShoppers(r io.Reader) ([]shopper, error) {
	var shoppers []shopper
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		var s shopper
		if err := json.Unmarshal(lines.Bytes(), &s); err != nil {
			return nil, fmt.Errorf("line %d, %q: %w", len(shoppers)+1, lines.Text(), err)
		}
		shoppers = append(shoppers, s)
	}
	return shoppers, lines.Err()
}

// booking is a booking in Postgres that is confirmed, or was until it was canceled.
type booking struct {
	HoldID      uuid.UUID
	SeatIDs     []int64
	TotalCents  int64
	ProviderRef string
	Canceled    bool
}

// run is everything that is known about a load test after it.
type run struct {
	users          int
	shoppers       []shopper
	serverErrors   float64 // from 0 to 1
	seats          int
	bookings       []booking
	captured       map[string]int64 // cents by PaymentIntent, from fakepay
	refunded       map[string]int64 // the same for what went back
	canceling      bool             // shoppers also cancel, in the scenario for that
	audits         []audit
	unfinished     int           // holds and payments that never ended
	slowestRelease time.Duration // of an expired hold, by the sweeper
	admitPerMinute int
	hasLobby       bool
	live           liveReport
	// Only for the failure demo.
	timeline []entry
	outages  []outage
}

// audit is one of the queries in api/db/queries/audits.sql.
type audit struct {
	finds string
	rows  int
}

type result struct {
	name     string
	problems []string
}

const (
	checkReports   = "Every shopper reported back, and seats were sold"
	checkSoldTwice = "No two shoppers were told that they have the same seat at the same time"
	checkBookings  = "What the shoppers were told equals the bookings in Postgres"
	checkCaptures  = "The money at fakepay equals the bookings in Postgres"
	checkRefunds   = "Every canceled booking was refunded once and in full, and no other"
	checkAudits    = "The audit queries find nothing"
	checkExpiry    = "Every abandoned hold was over within a second of its end"
	checkRate      = "Nobody was let in faster than the admission rate allows"
	checkLive      = "The pages that stayed open show the same seats as Postgres"
	checkFinished  = "Every hold and payment came to an end"
	checkErrors    = "Fewer than 0.1% of requests failed on our side"
)

func check(r run) []result {
	var reports, soldTwice, bookings, captures, refunds, audits, expiry, finished, serverErrors []string

	if len(r.shoppers) != r.users {
		reports = append(reports, fmt.Sprintf("%d of %d shoppers reported", len(r.shoppers), r.users))
	}
	told := map[uuid.UUID]shopper{}
	owners := map[int64][]shopper{}
	for _, s := range r.shoppers {
		if s.Late {
			expiry = append(expiry, fmt.Sprintf("the hold of shopper %d", s.Shopper))
		}
		if s.Outcome != confirmed && s.Outcome != canceled {
			continue
		}
		told[s.HoldID] = s
		for _, seat := range s.SeatIDs {
			for _, other := range owners[seat] {
				if s.overlaps(other) {
					soldTwice = append(soldTwice, fmt.Sprintf("seat %d: shoppers %d and %d", seat, other.Shopper, s.Shopper))
				}
			}
			owners[seat] = append(owners[seat], s)
		}
	}
	if len(owners) == 0 {
		reports = append(reports, "nothing was sold")
	}

	booked := map[string]bool{}
	for _, b := range r.bookings {
		s, ok := told[b.HoldID]
		switch {
		case !ok:
			bookings = append(bookings, fmt.Sprintf("hold %s is booked, but no shopper was told", b.HoldID))
		case b.Canceled != (s.Outcome == canceled):
			bookings = append(bookings, fmt.Sprintf("hold %s: canceled is %t, but the shopper was told %q", b.HoldID, b.Canceled, s.Outcome))
		case !sameSeats(s.SeatIDs, b.SeatIDs):
			bookings = append(bookings, fmt.Sprintf("hold %s has seats %v, but the shopper was told %v", b.HoldID, b.SeatIDs, s.SeatIDs))
		}
		delete(told, b.HoldID)

		booked[b.ProviderRef] = true
		if cents := r.captured[b.ProviderRef]; cents != b.TotalCents {
			captures = append(captures, fmt.Sprintf("hold %s costs %d cents, and %d were taken", b.HoldID, b.TotalCents, cents))
		}
		due := int64(0)
		if b.Canceled {
			due = b.TotalCents
		}
		if cents := r.refunded[b.ProviderRef]; cents != due {
			refunds = append(refunds, fmt.Sprintf("hold %s should get %d cents back, and got %d", b.HoldID, due, cents))
		}
	}
	for holdID := range told {
		bookings = append(bookings, fmt.Sprintf("a shopper was told that hold %s is booked, and it isn't", holdID))
	}
	for ref, cents := range r.captured {
		if !booked[ref] {
			captures = append(captures, fmt.Sprintf("%s took %d cents without a booking", ref, cents))
		}
	}

	var rate, live []string
	if problem := fasterThan(r.admitPerMinute, r.shoppers); problem != "" {
		rate = append(rate, problem)
	}
	if r.hasLobby && !slices.ContainsFunc(r.shoppers, func(s shopper) bool { return s.Waited }) {
		reports = append(reports, "nobody had to wait, so the waiting room was not tested")
	}
	if r.canceling && r.soldAgain() == 0 {
		reports = append(reports, "no canceled seat was sold again, so canceling was not tested")
	}
	if r.live.Wrong > 0 || r.live.Compared == 0 {
		live = append(live, fmt.Sprintf("%d of %d are wrong", r.live.Wrong, r.live.Compared))
	}
	for _, a := range r.audits {
		if a.rows > 0 {
			audits = append(audits, fmt.Sprintf("%s: %d", a.finds, a.rows))
		}
	}
	if r.unfinished > 0 {
		finished = append(finished, fmt.Sprintf("%d are still open after %s", r.unfinished, finishTimeout))
	}
	if r.serverErrors >= maxServerErrors {
		serverErrors = append(serverErrors, fmt.Sprintf("%.2f%% failed", 100*r.serverErrors))
	}
	results := []result{
		{checkSoldTwice, soldTwice},
		{checkBookings, bookings},
		{checkCaptures, captures},
		{checkRefunds, refunds},
		{checkAudits, audits},
		{checkExpiry, expiry},
		{checkRate, rate},
		{checkLive, live},
		{checkFinished, finished},
		{checkReports, reports},
	}
	if r.timeline != nil {
		return append(results, checkFailures(r)...)
	}
	return append(results, result{checkErrors, serverErrors})
}

// soldAgain counts the seats that were sold after a booking with them was canceled.
func (r run) soldAgain() (seats int) {
	times := map[int64]int{}
	for _, b := range r.bookings {
		for _, seat := range b.SeatIDs {
			times[seat]++
		}
	}
	for _, n := range times {
		if n > 1 {
			seats++
		}
	}
	return seats
}

// fasterThan looks at every span of time in which people were let in. The rate
// allows one second's worth at once, and then so many per second. The times are
// cut to whole seconds, so a span can be up to one second longer than it looks.
func fasterThan(perMinute int, shoppers []shopper) string {
	admitted := map[int64]int{}
	for _, s := range shoppers {
		if !s.AdmittedUntil.IsZero() {
			admitted[s.AdmittedUntil.Unix()]++
		}
	}
	seconds := slices.Sorted(maps.Keys(admitted))
	burst := (perMinute + 59) / 60
	for i, from := range seconds {
		people := 0
		for _, to := range seconds[i:] {
			people += admitted[to]
			span := int(to-from) + 1
			if allowed := burst + (perMinute*span+59)/60; people > allowed {
				return fmt.Sprintf("%d people in %d seconds, and %d are allowed", people, span, allowed)
			}
		}
	}
	return ""
}

func sameSeats(a, b []int64) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}
