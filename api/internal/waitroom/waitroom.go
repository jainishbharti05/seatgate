// Package waitroom controls how fast people reach the booking endpoints. The
// queue is in Redis. It decides who may hold seats and when, but never who owns
// one, so nothing here can sell a seat twice. docs/WAITING_ROOM.md has the design.
package waitroom

import (
	"errors"
	"fmt"
	"time"
	"uuid"

	_ "embed"

	"github.com/redis/go-redis/v9"
)

var (
	ErrEventNotFound = errors.New("event not found")
	ErrLobbyNotOpen  = errors.New("the lobby has not opened")
	ErrSaleEnded     = errors.New("the sale has ended")
	ErrNotQueued     = errors.New("not in the queue")
	// ErrUnavailable means that Redis didn't do what we asked.
	ErrUnavailable = errors.New("the waiting room is unavailable")
)

const (
	admissionLifetime = 10 * time.Minute
	// absentAfter is long, because browsers slow down timers in background tabs.
	absentAfter = 2 * time.Minute
	// admitLimit is the most people that one call of the admit script looks at.
	admitLimit = 500
	// keepQueue is how long the keys stay after the event starts.
	keepQueue = 24 * time.Hour

	redisTimeout = time.Second
)

// The embed lines put the files into the program when it is built.
var (
	//go:embed admit.lua
	admitLua string
	//go:embed visit.lua
	visitLua string

	visitScript = redis.NewScript(admitLua + visitLua)
	admitScript = redis.NewScript(admitLua + `
return admit(now, tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3]), tonumber(ARGV[4]), tonumber(ARGV[5]))`)
	// An admission that has ended stays in the set until the next one is added.
	countScript = redis.NewScript(admitLua + `
return {redis.call('ZCARD', KEYS[1]), redis.call('ZCOUNT', KEYS[3], '(' .. now, '+inf'),
        tonumber(redis.call('HGET', KEYS[4], 'total') or '0')}`)
)

// Connect returns a client that gives up quickly, because people are waiting
// for the answer. It succeeds even while Redis is down.
func Connect(url string) (*redis.Client, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse Redis URL: %w", err)
	}
	opts.DialTimeout = redisTimeout
	opts.DialerRetries = 1
	opts.ReadTimeout = redisTimeout
	opts.WriteTimeout = redisTimeout
	opts.MaxRetries = 1 // both scripts can run twice without harm
	opts.ContextTimeoutEnabled = true
	return redis.NewClient(opts), nil
}

// keys returns the keys of an event in the order that the scripts expect. The
// braces keep them on one node of a Redis cluster, where a script needs them.
func keys(eventID uuid.UUID) []string {
	names := []string{"queue", "seen", "admitted", "bucket", "epoch", "restored", "pause"}
	for i, name := range names {
		names[i] = "wr:{" + eventID.String() + "}:" + name
	}
	return names
}

func unavailable(err error) error {
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}
