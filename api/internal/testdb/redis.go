package testdb

import (
	"context"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/redis"
)

// redisImage matches the version in deploy/compose.yaml.
const redisImage = "redis:8-alpine"

var startRedis = sync.OnceValues(func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := redis.Run(ctx, redisImage)
	if err != nil {
		return "", err
	}
	return c.ConnectionString(ctx)
})

// RedisURL is the address of the package's Redis. Tests share it, so each test
// should create its own event.
func RedisURL(t *testing.T) string {
	t.Helper()
	url, err := startRedis()
	require.NoError(t, err)
	return url
}

// Redis connects to it.
func Redis(t *testing.T) *goredis.Client {
	t.Helper()
	opts, err := goredis.ParseURL(RedisURL(t))
	require.NoError(t, err)
	rdb := goredis.NewClient(opts)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}
