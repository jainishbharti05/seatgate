package ratelimit_test

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/ratelimit"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func newLimiter(rdb *redis.Client) *ratelimit.Limiter {
	return ratelimit.New(rdb, slog.New(slog.DiscardHandler))
}

// allowed asks n times and counts how often the answer is yes.
func allowed(t *testing.T, l *ratelimit.Limiter, key string, limit ratelimit.Limit, n int) int {
	t.Helper()
	yes := 0
	for range n {
		if l.Take(t.Context(), key, limit) == 0 {
			yes++
		}
	}
	return yes
}

func TestTheBurstPassesAndThenTheRateCounts(t *testing.T) {
	l, key := newLimiter(testdb.Redis(t)), uuid.New().String()
	l.WaitForRedis()
	limit := ratelimit.Limit{PerMinute: 120, Burst: 3} // one every 500 ms

	require.Equal(t, 3, allowed(t, l, key, limit, 3))
	wait := l.Take(t.Context(), key, limit)
	require.Greater(t, wait, 300*time.Millisecond)
	require.LessOrEqual(t, wait, 500*time.Millisecond)

	// The wait is honest: after it there is room for one, not for two. The
	// refused request above didn't make it longer.
	time.Sleep(wait)
	require.Equal(t, 1, allowed(t, l, key, limit, 2))
	require.Equal(t, 1, allowed(t, l, uuid.New().String(), limit, 1), "someone else has their own limit")
}

func TestAllInstancesShareOneLimit(t *testing.T) {
	key, limit := uuid.New().String(), ratelimit.Limit{PerMinute: 1, Burst: 20}
	var yes atomic.Int64
	var instances sync.WaitGroup
	for range 4 {
		l := newLimiter(testdb.Redis(t))
		l.WaitForRedis()
		for range 25 {
			instances.Go(func() {
				if l.Take(t.Context(), key, limit) == 0 {
					yes.Add(1)
				}
			})
		}
	}
	instances.Wait()
	require.EqualValues(t, 20, yes.Load())
}

func TestRedisForgetsPeopleWhoStop(t *testing.T) {
	rdb, key := testdb.Redis(t), uuid.New().String()
	l := newLimiter(rdb)
	l.WaitForRedis()
	l.Take(t.Context(), key, ratelimit.Limit{PerMinute: 60, Burst: 5})
	require.EqualValues(t, 1, rdb.Exists(t.Context(), "limit:"+key).Val())
	require.Eventually(t, func() bool {
		return rdb.Exists(t.Context(), "limit:"+key).Val() == 0
	}, 2*time.Second, 20*time.Millisecond)
}

func TestWithoutRedisTheLimitIsKeptInMemoryUntilItIsBack(t *testing.T) {
	opts, err := redis.ParseURL(testdb.RedisURL(t))
	require.NoError(t, err)
	var down atomic.Bool
	opts.MaxRetries, opts.DialerRetries, opts.ConnMaxLifetime = -1, 1, time.Nanosecond // a new connection each time
	opts.Dialer = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if down.Load() {
			return nil, errors.New("no Redis here")
		}
		return new(net.Dialer).DialContext(ctx, network, addr)
	}
	rdb := redis.NewClient(opts)
	defer rdb.Close()
	l, limit := newLimiter(rdb), ratelimit.Limit{PerMinute: 1, Burst: 5}

	down.Store(true)
	key := uuid.New().String()
	require.Equal(t, 5, allowed(t, l, key, limit, 20))
	require.Greater(t, l.Take(t.Context(), key, limit), 50*time.Second)

	down.Store(false)
	require.Eventually(t, func() bool {
		l.Take(t.Context(), key, limit)
		return testdb.Redis(t).Exists(t.Context(), "limit:"+key).Val() == 1
	}, 5*time.Second, 100*time.Millisecond)
}

// A Redis that accepts connections and never answers is worse than none.
func TestASilentRedisDoesNotSlowEveryRequest(t *testing.T) {
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer silent.Close()
	rdb := redis.NewClient(&redis.Options{Addr: silent.Addr().String(), ContextTimeoutEnabled: true})
	defer rdb.Close()

	start := time.Now()
	require.Equal(t, 5, allowed(t, newLimiter(rdb), "x", ratelimit.Limit{PerMinute: 1, Burst: 5}, 1000))
	require.Less(t, time.Since(start), 500*time.Millisecond)
}
