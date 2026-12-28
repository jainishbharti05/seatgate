// Package ratelimit limits how often one person or one address may ask for
// something. All api instances share the limits through Redis. While Redis is
// away, each instance keeps its own in memory, so an outage neither stops
// people from buying nor opens the door.
package ratelimit

import (
	"context"
	_ "embed"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// redisTimeout is short, because this comes on top of every request.
	redisTimeout = 100 * time.Millisecond
	// retryRedis is how long Redis is left alone after it failed. Otherwise
	// every request would wait for the timeout.
	retryRedis = time.Second
)

//go:embed take.lua
var takeLua string

var takeScript = redis.NewScript(takeLua)

// Limit allows Burst requests at once, and after that PerMinute at a steady
// pace. Both must be positive.
type Limit struct{ PerMinute, Burst int }

func (l Limit) interval() time.Duration { return time.Minute / time.Duration(l.PerMinute) }

type Limiter struct {
	rdb    *redis.Client
	logger *slog.Logger
	memory memory
	// timeout is redisTimeout, except in tests that must not depend on the speed
	// of the machine.
	timeout time.Duration
	// retryAt is when to try Redis again, in Unix nanoseconds, or 0 while it works.
	retryAt atomic.Int64
}

func New(rdb *redis.Client, logger *slog.Logger) *Limiter {
	return &Limiter{rdb: rdb, logger: logger, timeout: redisTimeout}
}

// Take counts one request against the limit of key. It returns 0 if the request
// may go on, and otherwise how long to wait. A refused request doesn't count.
func (l *Limiter) Take(ctx context.Context, key string, limit Limit) time.Duration {
	now := time.Now()
	retryAt := l.retryAt.Load()
	// Of all requests that find the pause over, only one moves the time on and
	// tries Redis. The others don't wait for it.
	if retryAt != 0 && (now.UnixNano() < retryAt || !l.retryAt.CompareAndSwap(retryAt, now.Add(retryRedis).UnixNano())) {
		return l.memory.take(now, key, limit)
	}

	redisCtx, cancel := context.WithTimeout(ctx, l.timeout)
	defer cancel()
	wait, err := takeScript.Run(redisCtx, l.rdb, []string{"limit:" + key}, limit.interval().Microseconds(), limit.Burst).Int64()
	if err == nil {
		if l.retryAt.Swap(0) != 0 {
			l.logger.Info("rate limits are in Redis again")
		}
		return time.Duration(wait) * time.Microsecond
	}
	if ctx.Err() == nil { // otherwise the visitor left, which says nothing about Redis
		if l.retryAt.Swap(time.Now().Add(retryRedis).UnixNano()) == 0 {
			l.logger.Warn("rate limits are in memory, because Redis doesn't answer", "error", err)
		}
	}
	return l.memory.take(now, key, limit)
}
