//go:build integration

package cache_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/cache"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// The tests run on logical database 15 of the `make up` Redis, so they never touch what the API
// caches in database 0. REDIS_URL overrides the Compose default.
const redisTestURL = "redis://:heimdall@localhost:6379/15" //nolint:gosec // dev-only Compose default

func integrationRedis(ctx context.Context, t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("REDIS_URL")
	if url == "" {
		url = redisTestURL
	}
	rdb, err := cache.NewClient(url)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rdb.Close() })
	require.NoError(t, rdb.Ping(ctx).Err(), "is the stack up? run make up")
	return rdb
}

func TestCacheIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rdb := integrationRedis(ctx, t)

	t.Run("miss, hit and invalidate", func(t *testing.T) {
		log, logs := newLogger()
		project, user := uuid.New(), uuid.New() // fresh keys on every run
		src := &fakeRoles{roles: map[member]store.ProjectRole{{project, user}: store.ProjectRoleOwner}}
		c := cache.NewProjectRoles(rdb, src, log, testTTL)
		t.Cleanup(func() { _ = c.Invalidate(context.Background(), project, user) })

		for range 2 {
			got, err := c.Get(ctx, project, user)
			require.NoError(t, err)
			assert.Equal(t, store.ProjectRoleOwner, got)
		}
		assert.Equal(t, 1, src.calls)

		src.roles[member{project, user}] = store.ProjectRoleViewer
		require.NoError(t, c.Invalidate(ctx, project, user))
		got, err := c.Get(ctx, project, user)
		require.NoError(t, err)
		assert.Equal(t, store.ProjectRoleViewer, got)
		assert.Empty(t, logs.String())
	})

	t.Run("entry expires", func(t *testing.T) {
		log, logs := newLogger()
		key := uuid.NewString()
		c, src := cache.New[item](rdb, log, "heimdall-test", 200*time.Millisecond), &source{val: item{N: 1}}
		_, err := c.Get(ctx, key, src.load)
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			n, err := rdb.Exists(ctx, "heimdall-test:"+key).Result()
			return err == nil && n == 0
		}, 5*time.Second, 50*time.Millisecond)
		_, err = c.Get(ctx, key, src.load)
		require.NoError(t, err)
		assert.Equal(t, 2, src.calls)
		assert.Empty(t, logs.String())
	})

	t.Run("unreachable redis falls back to the source", func(t *testing.T) {
		down, err := cache.NewClient("redis://127.0.0.1:1")
		require.NoError(t, err)
		t.Cleanup(func() { _ = down.Close() })
		log, logs := newLogger()
		c, src := cache.New[item](down, log, "heimdall-test", testTTL), &source{val: item{N: 7}}
		start := time.Now()
		got, err := c.Get(ctx, "k", src.load)
		require.NoError(t, err)
		assert.Equal(t, 7, got.N)
		assert.Less(t, time.Since(start), 5*time.Second)
		assert.Contains(t, logs.String(), "level=ERROR")
	})
}
