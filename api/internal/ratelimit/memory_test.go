package ratelimit

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestMemoryForgetsPeopleWhoStop(t *testing.T) {
	var m memory
	now, limit := time.Now(), Limit{PerMinute: 60, Burst: 10}
	for range 1000 {
		m.take(now, uuid.New().String(), limit)
	}
	for range 10 {
		m.take(now.Add(cleanupInterval), "still here", limit)
	}
	require.Len(t, m.people, 1)

	// Someone who is still limited is not forgotten, which would let them go on.
	slow := Limit{PerMinute: 1, Burst: 1}
	now = now.Add(cleanupInterval)
	require.Zero(t, m.take(now, "slow", slow))
	require.Positive(t, m.take(now.Add(cleanupInterval*3/4), "slow", slow))
}
