package ratelimit

import "time"

// WaitForRedis makes l wait for a slow Redis instead of counting in memory.
func (l *Limiter) WaitForRedis() { l.timeout = 30 * time.Second }
