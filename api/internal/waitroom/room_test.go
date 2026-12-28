package waitroom_test

import (
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// house is a waiting room on real Redis and Postgres, for one event.
type house struct {
	t     *testing.T
	pool  *pgxpool.Pool
	rdb   *redis.Client
	room  *waitroom.Room
	event uuid.UUID
}

const (
	open   = -time.Minute // the sale has been open for a minute
	closed = time.Hour    // it opens in an hour, and the lobby is open
)

func newHouse(t *testing.T, saleStartsIn time.Duration, perMinute int) *house {
	t.Helper()
	h := &house{t: t, pool: testdb.OwnPool(t), rdb: testdb.Redis(t)}
	titleID, venueID := testdb.NewTitleAndVenue(t, h.pool)
	h.event = testdb.QueryOne[uuid.UUID](t, h.pool, `
		INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
		VALUES ($1, $2, now() + interval '1 day', now() - interval '2 minutes', now() + make_interval(secs => $3), $4)
		RETURNING id`, titleID, venueID, saleStartsIn.Seconds(), perMinute)
	h.room = h.newRoom()
	return h
}

// newRoom is another api instance.
func (h *house) newRoom() *waitroom.Room {
	return waitroom.NewRoom(h.rdb, h.pool, waitroom.NewTokens([]byte(testKey)), slog.New(slog.DiscardHandler))
}

func (h *house) admitter() *waitroom.Admitter { return waitroom.NewAdmitter(h.rdb, h.pool) }

func (h *house) join(user uuid.UUID) waitroom.Status {
	h.t.Helper()
	s, err := h.room.Join(h.t.Context(), h.event, user)
	require.NoError(h.t, err)
	return s
}

func (h *house) poll(user uuid.UUID, ticket string) waitroom.Status {
	h.t.Helper()
	s, err := h.room.Poll(h.t.Context(), h.event, user, ticket)
	require.NoError(h.t, err)
	return s
}

func (h *house) key(name string) string { return "wr:{" + h.event.String() + "}:" + name }

func (h *house) admitted() int {
	h.t.Helper()
	n, err := h.rdb.ZCard(h.t.Context(), h.key("admitted")).Result()
	require.NoError(h.t, err)
	return int(n)
}

// fill puts people in the queue, one after the other.
func (h *house) fill(count int) []uuid.UUID {
	h.t.Helper()
	users := make([]uuid.UUID, count)
	for i := range users {
		users[i] = uuid.New()
		h.join(users[i])
		time.Sleep(2 * time.Millisecond) // the order within a millisecond is not defined
	}
	return users
}

// wipe is a Redis that comes back empty.
func (h *house) wipe() {
	h.t.Helper()
	keys, err := h.rdb.Keys(h.t.Context(), h.key("*")).Result()
	require.NoError(h.t, err)
	require.NotEmpty(h.t, keys)
	require.NoError(h.t, h.rdb.Del(h.t.Context(), keys...).Err())
	require.NoError(h.t, h.rdb.ScriptFlush(h.t.Context()).Err())
}

func (h *house) setRate(perMinute int) {
	h.t.Helper()
	testdb.Exec(h.t, h.pool, `UPDATE events SET admit_per_minute = $1`, perMinute)
}

func (h *house) openSale() {
	h.t.Helper()
	testdb.Exec(h.t, h.pool, `UPDATE events SET sale_starts_at = now() - interval '1 second'`)
	h.room.ForgetFreshness()
}

func TestFirstPersonInAQuietSaleIsAdmittedAtOnce(t *testing.T) {
	h := newHouse(t, open, 60)
	user := uuid.New()
	s := h.join(user)
	require.Equal(t, "admitted", s.Status)
	require.WithinDuration(t, time.Now().Add(10*time.Minute), s.AdmissionExpiresAt, 5*time.Second)
	require.NoError(t, waitroom.NewTokens([]byte(testKey)).CheckAdmission(s.AdmissionToken, h.event, user))

	again := h.poll(user, "")
	require.Equal(t, "admitted", again.Status)
	require.Equal(t, s.AdmissionExpiresAt, again.AdmissionExpiresAt, "asking again must not extend it")
}

func TestLaterPeopleWaitInOrderOfArrival(t *testing.T) {
	h := newHouse(t, open, 60)
	h.fill(1) // uses the only free place this second
	users := h.fill(5)
	last := h.poll(users[4], "")
	require.Equal(t, "waiting", last.Status)
	// One more may have been let in while the others joined.
	require.InDelta(t, 5, last.Position, 1)
	require.Equal(t, last.Position, last.QueueLength)
	require.Equal(t, last.Position, *last.EstimatedWaitSeconds, "at 60 per minute, a place is a second")
	require.NotEmpty(t, last.Ticket)
	require.GreaterOrEqual(t, last.PollAfterMS, 2000)
	require.LessOrEqual(t, last.PollAfterMS, 2400)
	require.Less(t, h.poll(users[3], "").Position, last.Position)
}

func TestLobbyShufflesEveryoneAndLaterPeopleQueueBehind(t *testing.T) {
	h := newHouse(t, closed, 60)
	users := h.fill(200)
	early := 0 // how many of the first 100 to arrive are in the first 100 places
	for _, user := range users[:100] {
		s := h.poll(user, "")
		require.Equal(t, "waiting", s.Status)
		require.Nil(t, s.EstimatedWaitSeconds)
		if s.Position <= 100 {
			early++
		}
	}
	require.InDelta(t, 50, early, 30, "arriving first must not help")

	require.NoError(t, h.admitter().Admit(t.Context()))
	require.Zero(t, h.admitted(), "nobody is admitted before the sale")

	h.setRate(0) // so the positions stay
	h.openSale()
	late := h.fill(2)
	require.Equal(t, 201, h.poll(late[0], "").Position)
	require.Equal(t, 202, h.poll(late[1], "").Position)
}

func TestNobodyCanDrawAnotherPlaceInTheLobby(t *testing.T) {
	h := newHouse(t, closed, 60)
	users := h.fill(100)
	before := h.poll(users[0], "").Position
	require.Equal(t, before, h.join(users[0]).Position)

	require.NoError(t, h.room.Leave(t.Context(), h.event, users[0]))
	_, err := h.room.Poll(t.Context(), h.event, users[0], "")
	require.ErrorIs(t, err, waitroom.ErrNotQueued)
	require.Equal(t, before, h.join(users[0]).Position, "leaving and joining must not roll again")
}

func TestRateHoldsWithFourWorkers(t *testing.T) {
	h := newHouse(t, open, 0)
	h.fill(200)
	h.setRate(600) // 10 a second, and at most 10 at once
	start := time.Now()
	var g errgroup.Group
	for range 4 {
		worker := h.admitter()
		g.Go(func() error {
			for time.Since(start) < 5*time.Second {
				if err := worker.Admit(t.Context()); err != nil {
					return err
				}
				time.Sleep(50 * time.Millisecond)
			}
			return nil
		})
	}
	require.NoError(t, g.Wait())
	most := 10 + int(time.Since(start).Seconds()*10) + 1
	require.LessOrEqual(t, h.admitted(), most)
	require.GreaterOrEqual(t, h.admitted(), 55)
}

func TestRateZeroPausesAdmissions(t *testing.T) {
	h := newHouse(t, open, 0)
	s := h.join(uuid.New())
	require.Equal(t, "waiting", s.Status)
	require.Nil(t, s.EstimatedWaitSeconds)
	require.NoError(t, h.admitter().Admit(t.Context()))
	require.Zero(t, h.admitted())
}

func TestPeopleWhoLeftDoNotUsePlaces(t *testing.T) {
	h := newHouse(t, open, 0)
	users := h.fill(3)
	twoMinutesAgo := float64(time.Now().Add(-121 * time.Second).UnixMilli())
	for _, gone := range users[:2] {
		require.NoError(t, h.rdb.ZAdd(t.Context(), h.key("seen"), redis.Z{Score: twoMinutesAgo, Member: gone.String()}).Err())
	}
	h.setRate(60) // one person at a time
	require.NoError(t, h.admitter().Admit(t.Context()))
	require.Equal(t, "admitted", h.poll(users[2], "").Status)
	_, err := h.room.Poll(t.Context(), h.event, users[0], "")
	require.ErrorIs(t, err, waitroom.ErrNotQueued)
}

func TestAnEndedAdmissionGoesToTheBackOfTheQueue(t *testing.T) {
	h := newHouse(t, open, 60)
	user := uuid.New()
	require.Equal(t, "admitted", h.join(user).Status)
	require.NoError(t, h.rdb.ZAdd(t.Context(), h.key("admitted"),
		redis.Z{Score: float64(time.Now().Add(-time.Second).UnixMilli()), Member: user.String()}).Err())
	h.setRate(0)
	h.room.ForgetFreshness()
	_, err := h.room.Poll(t.Context(), h.event, user, "")
	require.ErrorIs(t, err, waitroom.ErrNotQueued)
	h.fill(1)
	require.Equal(t, 2, h.join(user).Position)
}

func TestOrderSurvivesWipingRedis(t *testing.T) {
	h := newHouse(t, closed, 6000)
	users := h.fill(300)
	h.setRate(0)
	h.openSale()
	users = append(users, h.fill(100)...) // the queue is a mix of lobby and later people

	position, ticket := map[uuid.UUID]int{}, map[uuid.UUID]string{}
	for _, user := range users {
		s := h.poll(user, "")
		position[user], ticket[user] = s.Position, s.Ticket
	}
	h.setRate(6000)
	h.room.ForgetFreshness()
	h.wipe()

	rand.Shuffle(len(users), func(i, j int) { users[i], users[j] = users[j], users[i] })
	var g errgroup.Group
	g.SetLimit(20)
	for _, user := range users {
		g.Go(func() error {
			_, err := h.room.Poll(t.Context(), h.event, user, ticket[user])
			return err
		})
	}
	require.NoError(t, g.Wait())
	require.NoError(t, h.admitter().Admit(t.Context()))
	require.Zero(t, h.admitted(), "admissions wait until people had time to come back")
	for _, user := range users {
		require.Equal(t, position[user], h.poll(user, ticket[user]).Position)
	}

	// The pause ends by itself. The test doesn't wait for it.
	left, err := h.rdb.PTTL(t.Context(), h.key("pause")).Result()
	require.NoError(t, err)
	require.Greater(t, left, 20*time.Second)
	require.LessOrEqual(t, left, 30*time.Second)
	require.NoError(t, h.rdb.Del(t.Context(), h.key("pause")).Err())
	require.NoError(t, h.admitter().Admit(t.Context()))
	require.Equal(t, 100, h.admitted())
	for _, user := range users {
		if position[user] <= 100 {
			require.Equal(t, "admitted", h.poll(user, "").Status)
		}
	}
}

func TestStragglersDoNotPauseAdmissionsAgain(t *testing.T) {
	h := newHouse(t, open, 0)
	users := h.fill(2)
	tickets := []string{h.poll(users[0], "").Ticket, h.poll(users[1], "").Ticket}
	h.wipe()
	h.poll(users[0], tickets[0])
	require.NoError(t, h.rdb.Del(t.Context(), h.key("pause")).Err()) // 30 seconds later
	h.poll(users[1], tickets[1])
	require.Zero(t, h.rdb.Exists(t.Context(), h.key("pause")).Val())
}

func TestATicketWorksOnlyOnceAndOnlyAfterDataLoss(t *testing.T) {
	h := newHouse(t, open, 0)
	users := h.fill(2)
	ticket := h.poll(users[0], "").Ticket
	refused := func(user uuid.UUID, ticket string) {
		t.Helper()
		_, err := h.room.Poll(t.Context(), h.event, user, ticket)
		require.ErrorIs(t, err, waitroom.ErrNotQueued)
	}

	require.NoError(t, h.room.Leave(t.Context(), h.event, users[0]))
	refused(users[0], ticket) // nothing was lost

	h.wipe()
	refused(users[1], ticket) // someone else's
	refused(users[1], ticket+"x")
	admission, err := waitroom.NewTokens([]byte(testKey)).NewAdmission(h.event, users[0], time.Now().Add(time.Hour))
	require.NoError(t, err)
	refused(users[0], admission)

	require.Equal(t, 1, h.poll(users[0], ticket).Position)
	require.NoError(t, h.room.Leave(t.Context(), h.event, users[0]))
	refused(users[0], ticket) // used
}

func TestWhenTheWaitingRoomIsNotOpen(t *testing.T) {
	h := newHouse(t, closed, 60)
	_, err := h.room.Join(t.Context(), uuid.New(), uuid.New())
	require.ErrorIs(t, err, waitroom.ErrEventNotFound)

	testdb.Exec(t, h.pool, `UPDATE events SET lobby_opens_at = now() + interval '1 minute'`)
	_, err = h.room.Join(t.Context(), h.event, uuid.New())
	require.ErrorIs(t, err, waitroom.ErrLobbyNotOpen)

	testdb.Exec(t, h.pool, `UPDATE events SET lobby_opens_at = now() - interval '1 hour', sale_starts_at = now() - interval '1 hour'`)
	h.room.ForgetFreshness()
	user := uuid.New()
	h.join(user)
	testdb.Exec(t, h.pool, `UPDATE events SET starts_at = now() - interval '1 second'`)
	h.room.ForgetFreshness()
	_, err = h.room.Join(t.Context(), h.event, user)
	require.ErrorIs(t, err, waitroom.ErrSaleEnded)
	_, err = h.room.Poll(t.Context(), h.event, user, "")
	require.ErrorIs(t, err, waitroom.ErrNotQueued, "joining then says that the sale has ended")
}

func TestUnreachableRedisIsUnavailableWithinSeconds(t *testing.T) {
	h := newHouse(t, open, 60)
	rdb, err := waitroom.Connect("redis://127.0.0.1:1/0")
	require.NoError(t, err)
	defer rdb.Close()
	room := waitroom.NewRoom(rdb, h.pool, waitroom.NewTokens([]byte(testKey)), slog.New(slog.DiscardHandler))
	start := time.Now()
	_, err = room.Join(t.Context(), h.event, uuid.New())
	require.ErrorIs(t, err, waitroom.ErrUnavailable)
	_, err = room.Poll(t.Context(), h.event, uuid.New(), "")
	require.ErrorIs(t, err, waitroom.ErrUnavailable)
	require.ErrorIs(t, room.Leave(t.Context(), h.event, uuid.New()), waitroom.ErrUnavailable)
	require.ErrorIs(t, waitroom.NewAdmitter(rdb, h.pool).Admit(t.Context()), waitroom.ErrUnavailable)
	require.Less(t, time.Since(start), 6*time.Second)
}

func TestWithoutPostgresPeopleKeepTheirPlaceAndNobodyIsAdmitted(t *testing.T) {
	h := newHouse(t, open, 0)
	user := h.fill(1)[0]
	h.setRate(60)
	h.pool.Close()
	h.room.ForgetFreshness()
	require.Equal(t, 1, h.poll(user, "").Position)
	require.Error(t, h.admitter().Admit(t.Context()))
	require.Zero(t, h.admitted())
}

func TestQueuesAreForgottenADayAfterTheEvent(t *testing.T) {
	h := newHouse(t, open, 0)
	h.fill(2)
	require.NoError(t, h.rdb.Set(t.Context(), h.key("pause"), "1", 30*time.Second).Err())
	require.NoError(t, h.admitter().SetExpiry(t.Context()))
	require.LessOrEqual(t, h.rdb.TTL(t.Context(), h.key("pause")).Val(), 30*time.Second, "a longer pause would stop the sale")
	for _, name := range []string{"queue", "seen", "epoch"} {
		left, err := h.rdb.TTL(t.Context(), h.key(name)).Result()
		require.NoError(t, err)
		require.InDelta(t, (48 * time.Hour).Seconds(), left.Seconds(), 60, name)
	}
	h.join(uuid.New())
	require.Positive(t, h.rdb.TTL(t.Context(), h.key("queue")).Val(), "later writes must keep it")
}

func TestLosingTheQueueIsLogged(t *testing.T) {
	h := newHouse(t, open, 0)
	var logs lockedBuffer
	h.room = waitroom.NewRoom(h.rdb, h.pool, waitroom.NewTokens([]byte(testKey)), slog.New(slog.NewTextHandler(&logs, nil)))
	h.fill(2)
	require.Empty(t, logs.String())
	h.wipe()
	h.fill(2)
	require.Contains(t, logs.String(), "level=WARN")
	require.Contains(t, logs.String(), h.event.String())
}

func TestCountsShowTheLineAndWhoIsStillAdmitted(t *testing.T) {
	h := newHouse(t, open, 0)
	counts := func() waitroom.Counts {
		c, err := h.room.Counts(t.Context(), h.event)
		require.NoError(t, err)
		return c
	}
	require.Zero(t, counts())
	h.fill(3)
	require.Equal(t, waitroom.Counts{Waiting: 3}, counts())

	now := time.Now()
	for user, until := range map[string]time.Time{"still": now.Add(time.Minute), "ended": now.Add(-time.Minute)} {
		require.NoError(t, h.rdb.ZAdd(t.Context(), h.key("admitted"), redis.Z{Score: float64(until.UnixMilli()), Member: user}).Err())
	}
	require.Equal(t, waitroom.Counts{Waiting: 3, Admitted: 1}, counts())

	rdb, err := waitroom.Connect("redis://127.0.0.1:1/0")
	require.NoError(t, err)
	defer rdb.Close()
	_, err = waitroom.NewRoom(rdb, h.pool, waitroom.NewTokens([]byte(testKey)), slog.New(slog.DiscardHandler)).Counts(t.Context(), h.event)
	require.ErrorIs(t, err, waitroom.ErrUnavailable)
}

func TestEveryoneWhoGetsInIsCounted(t *testing.T) {
	h := newHouse(t, open, 0)
	total := func() int {
		c, err := h.room.Counts(t.Context(), h.event)
		require.NoError(t, err)
		return c.AdmittedTotal
	}
	h.fill(3)
	require.Zero(t, total())

	testdb.Exec(t, h.pool, `UPDATE events SET admit_per_minute = 600`)
	require.NoError(t, h.admitter().Admit(t.Context()))
	require.Equal(t, 3, total(), "by the worker")
	h.room.ForgetFreshness()
	require.Equal(t, "admitted", h.join(uuid.New()).Status)
	require.Equal(t, 4, total(), "at once when joining")

	// Unlike the number of valid admissions, this one never goes down.
	require.NoError(t, h.rdb.Del(t.Context(), h.key("admitted")).Err())
	require.Equal(t, 4, total())
}
