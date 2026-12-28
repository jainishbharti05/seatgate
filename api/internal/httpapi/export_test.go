package httpapi

import (
	"testing"
	"time"
)

// SetHeartbeat makes streams send their comment lines more often in one test.
func SetHeartbeat(t *testing.T, every time.Duration) {
	before := heartbeat
	heartbeat = every
	t.Cleanup(func() { heartbeat = before })
}
