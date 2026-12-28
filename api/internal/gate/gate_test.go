package gate_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/gate"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

var codes = ticket.NewCodes([]byte("a key that only this test uses"))

// soldTicket sells one seat of a new event and returns the event and the id of
// the ticket.
func soldTicket(t *testing.T, pool *pgxpool.Pool) (eventID uuid.UUID, ticketID int64) {
	t.Helper()
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 1)
	return eventID, testdb.SellSeat(t, pool, eventID, seats[0])
}

// The promise of this package: one ticket lets in one person, no matter how many
// gates scan it at the same moment.
func TestManyScansOfOneTicketLetInOnePerson(t *testing.T) {
	const scans, rounds = 50, 20
	pool := testdb.Pool(t)
	g := gate.NewService(pool, codes)
	for range rounds {
		eventID, ticketID := soldTicket(t, pool)
		admitted := race(t, pool, eventID, ticketID, scans, g.Scan)
		require.EqualValues(t, 1, admitted)
	}
	t.Logf("%d rounds of %d scans of one ticket, one person let in each time", rounds, scans)
}

// This tests the test above. A gate that first looks and then marks the ticket
// must let in several people, or a clean result proves nothing.
func TestManyScansCatchABrokenVersion(t *testing.T) {
	const scans = 50
	pool := testdb.Pool(t)
	eventID, ticketID := soldTicket(t, pool)

	// Nobody marks the ticket until two scans have seen it unused, so this
	// doesn't depend on luck.
	var looked atomic.Int64
	twoLooked := make(chan struct{})
	broken := func(ctx context.Context, _, scanID uuid.UUID, _ string) (gate.Answer, error) {
		var used bool
		if err := pool.QueryRow(ctx, `SELECT used_at IS NOT NULL FROM tickets WHERE id = $1`, ticketID).Scan(&used); err != nil {
			return gate.Answer{}, err
		}
		if used {
			return gate.Answer{Result: gate.AlreadyUsed}, nil
		}
		if looked.Add(1) == 2 {
			close(twoLooked)
		}
		select {
		case <-twoLooked:
		case <-time.After(30 * time.Second):
			return gate.Answer{}, errors.New("no second scan saw the ticket as unused")
		}
		_, err := pool.Exec(ctx, `UPDATE tickets SET used_at = now(), scan_id = $2 WHERE id = $1`, ticketID, scanID)
		return gate.Answer{Result: gate.Admitted}, err
	}
	admitted := race(t, pool, eventID, ticketID, scans, broken)
	t.Logf("broken version: %d scans of one ticket let in %d people", scans, admitted)
	require.Greater(t, admitted, int64(1), "the broken version was not caught")
}

type scanFunc func(ctx context.Context, eventID, scanID uuid.UUID, code string) (gate.Answer, error)

// race scans one ticket many times at the same moment and returns how many of
// the gates were told to let someone in. Every other gate has to hear that the
// ticket was used.
func race(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID, ticketID int64, scans int, scan scanFunc) int64 {
	t.Helper()
	openAllConnections(t, pool)
	var admitted atomic.Int64
	var g errgroup.Group
	start := make(chan struct{})
	for range scans {
		g.Go(func() error {
			<-start
			answer, err := scan(t.Context(), eventID, uuid.New(), codes.Code(ticketID))
			if err != nil {
				return err
			}
			switch answer.Result {
			case gate.Admitted:
				admitted.Add(1)
			case gate.AlreadyUsed:
			default:
				return errors.New("unexpected answer: " + answer.Result)
			}
			return nil
		})
	}
	close(start)
	require.NoError(t, g.Wait())
	return admitted.Load()
}

// openAllConnections fills the pool, because without open connections the first
// scan could be done before the second one has begun.
func openAllConnections(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var g errgroup.Group
	var all sync.WaitGroup
	all.Add(int(pool.Config().MaxConns))
	for range pool.Config().MaxConns {
		g.Go(func() error {
			conn, err := pool.Acquire(t.Context())
			all.Done()
			if err != nil {
				return err
			}
			all.Wait()
			conn.Release()
			return nil
		})
	}
	require.NoError(t, g.Wait())
}

func TestAScanWhoseAnswerWasLostCanBeSentAgain(t *testing.T) {
	pool := testdb.Pool(t)
	g := gate.NewService(pool, codes)
	eventID, ticketID := soldTicket(t, pool)
	code, scanID := codes.Code(ticketID), uuid.New()

	first, err := g.Scan(t.Context(), eventID, scanID, code)
	require.NoError(t, err)
	require.Equal(t, gate.Admitted, first.Result)
	require.Equal(t, &gate.Seat{Section: "Floor", Row: "A", Number: 1}, first.Seat)
	require.WithinDuration(t, time.Now(), *first.UsedAt, time.Minute)

	again, err := g.Scan(t.Context(), eventID, scanID, ticket.Spaced(code))
	require.NoError(t, err)
	require.Equal(t, first, again, "the same scan gets the same answer")

	other, err := g.Scan(t.Context(), eventID, uuid.New(), code)
	require.NoError(t, err)
	require.Equal(t, gate.AlreadyUsed, other.Result)
	require.Equal(t, first.Seat, other.Seat)
	require.Equal(t, first.UsedAt, other.UsedAt, "it says when the ticket was used first")
}

func TestATicketForAnotherEventStaysUnused(t *testing.T) {
	pool := testdb.Pool(t)
	g := gate.NewService(pool, codes)
	itsEvent, ticketID := soldTicket(t, pool)
	otherEvent, _ := soldTicket(t, pool)

	answer, err := g.Scan(t.Context(), otherEvent, uuid.New(), codes.Code(ticketID))
	require.NoError(t, err)
	require.Equal(t, gate.OtherEvent, answer.Result)
	require.Equal(t, itsEvent, answer.Event.ID, "it says where the ticket belongs")
	require.Nil(t, answer.UsedAt)

	answer, err = g.Scan(t.Context(), itsEvent, uuid.New(), codes.Code(ticketID))
	require.NoError(t, err)
	require.Equal(t, gate.Admitted, answer.Result)
}

func TestCodesWithoutAPaidTicketAreNotValid(t *testing.T) {
	pool := testdb.Pool(t)
	g := gate.NewService(pool, codes)
	eventID, ticketID := soldTicket(t, pool)
	testdb.Exec(t, pool, `UPDATE bookings SET status = 'capture_failed' WHERE id = (SELECT booking_id FROM tickets WHERE id = $1)`, ticketID)

	for name, code := range map[string]string{
		"not paid":     codes.Code(ticketID),
		"never sold":   codes.Code(ticketID ^ 1),
		"other key":    ticket.NewCodes([]byte("another key")).Code(ticketID),
		"another QR":   "https://example.com/menu",
		"empty":        "",
		"only newline": "\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n",
	} {
		answer, err := g.Scan(t.Context(), eventID, uuid.New(), code)
		require.NoError(t, err, name)
		require.Equal(t, gate.Answer{Result: gate.NotValid}, answer, name)
	}
	require.False(t, testdb.QueryOne[bool](t, pool, `SELECT used_at IS NOT NULL FROM tickets WHERE id = $1`, ticketID))
}
