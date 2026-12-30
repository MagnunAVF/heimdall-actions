package cache_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/cache"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

const testTTL = time.Minute

type item struct {
	Name string
	N    int
}

// source counts loads and returns a fixed answer.
type source struct {
	calls int
	val   item
	err   error
}

func (s *source) load(context.Context) (item, error) {
	s.calls++
	return s.val, s.err
}

func newRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb, err := cache.NewClient("redis://" + mr.Addr())
	require.NoError(t, err)
	t.Cleanup(func() { _ = rdb.Close() })
	return mr, rdb
}

func newLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

func TestCacheGet(t *testing.T) {
	want := item{Name: "a", N: 1}

	t.Run("miss loads once and saves with the ttl", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, logs := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: want}

		got, err := c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		assert.Equal(t, want, got)
		assert.Equal(t, 1, src.calls)
		raw, err := mr.Get("p:k")
		require.NoError(t, err)
		assert.JSONEq(t, `{"Name":"a","N":1}`, raw)
		assert.Equal(t, testTTL, mr.TTL("p:k"))
		assert.Empty(t, logs.String(), "a plain miss is not an error")
	})

	t.Run("hit skips the source", func(t *testing.T) {
		_, rdb := newRedis(t)
		log, _ := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: want}
		for range 2 {
			got, err := c.Get(t.Context(), "k", src.load)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		}
		assert.Equal(t, 1, src.calls)
	})

	t.Run("expired entry loads again", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: want}
		_, err := c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		mr.FastForward(testTTL + time.Second)
		_, err = c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		assert.Equal(t, 2, src.calls)
	})

	t.Run("redis down falls back to the source", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, logs := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: want}
		mr.Close()
		got, err := c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		assert.Equal(t, want, got)
		assert.Equal(t, 1, src.calls)
		assert.Contains(t, logs.String(), "level=ERROR")
	})

	t.Run("failed save still returns the value", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, logs := newLogger()
		c := cache.New[item](rdb, log, "p", testTTL)
		got, err := c.Get(t.Context(), "k", func(context.Context) (item, error) {
			mr.SetError("READONLY save refused") // the read worked; the save will not
			return want, nil
		})
		require.NoError(t, err)
		assert.Equal(t, want, got)
		assert.Contains(t, logs.String(), "level=ERROR")
	})

	t.Run("corrupt entry is a miss and is overwritten", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, logs := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: want}
		require.NoError(t, mr.Set("p:k", `{"Name":"partial","N":"x"}`))
		got, err := c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		assert.Equal(t, want, got)
		assert.Contains(t, logs.String(), "level=ERROR")
		raw, err := mr.Get("p:k")
		require.NoError(t, err)
		assert.JSONEq(t, `{"Name":"a","N":1}`, raw)
	})

	t.Run("stored null is a miss and is overwritten", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, logs := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: want}
		require.NoError(t, mr.Set("p:k", " null\n"))
		got, err := c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		assert.Equal(t, want, got)
		assert.Equal(t, 1, src.calls)
		assert.Contains(t, logs.String(), "level=ERROR")
		raw, err := mr.Get("p:k")
		require.NoError(t, err)
		assert.JSONEq(t, `{"Name":"a","N":1}`, raw)
	})

	t.Run("nil value is returned and not cached", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, logs := newLogger()
		c := cache.New[[]item](rdb, log, "p", testTTL)
		got, err := c.Get(t.Context(), "k", func(context.Context) ([]item, error) { return nil, nil })
		require.NoError(t, err)
		assert.Nil(t, got)
		assert.False(t, mr.Exists("p:k"))
		assert.Empty(t, logs.String())
	})

	t.Run("source error is returned and not cached", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		boom := errors.New("boom")
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{err: boom}
		_, err := c.Get(t.Context(), "k", src.load)
		require.ErrorIs(t, err, boom)
		assert.False(t, mr.Exists("p:k"))
	})

	t.Run("cancelled context", func(t *testing.T) {
		_, rdb := newRedis(t)
		log, logs := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: want}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := c.Get(ctx, "k", src.load)
		require.ErrorIs(t, err, context.Canceled)
		assert.Zero(t, src.calls)
		assert.Empty(t, logs.String(), "the caller leaving is not a Redis failure")
	})
}

func TestCacheInvalidate(t *testing.T) {
	t.Run("next read loads again", func(t *testing.T) {
		_, rdb := newRedis(t)
		log, _ := newLogger()
		c, src := cache.New[item](rdb, log, "p", testTTL), &source{val: item{N: 1}}
		_, err := c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		src.val.N = 2
		require.NoError(t, c.Invalidate(t.Context(), "k"))
		got, err := c.Get(t.Context(), "k", src.load)
		require.NoError(t, err)
		assert.Equal(t, 2, got.N)
	})

	t.Run("missing key", func(t *testing.T) {
		_, rdb := newRedis(t)
		log, _ := newLogger()
		require.NoError(t, cache.New[item](rdb, log, "p", testTTL).Invalidate(t.Context(), "k"))
	})

	t.Run("redis down", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		mr.Close()
		err := cache.New[item](rdb, log, "p", testTTL).Invalidate(t.Context(), "k")
		require.ErrorIs(t, err, errs.ErrUnavailable)
	})
}
