// Package cache is the Redis cache-aside layer in front of the store: a client constructor, a
// generic Cache and typed caches for the image whitelist and project roles.
//
// Reads fail open: when Redis is down or an entry is corrupt, the error is logged and the source
// answers. A read that overlaps an invalidation can save the old value again, so the TTL is the
// upper bound on how long a stale entry lives.
package cache

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// errNull is a stored JSON null. It decodes without an error into a zero value, such as an empty
// role, which must not pass for a cached answer.
var errNull = errors.New("null value")

// Cache stores values of type T as JSON under "<prefix>:<key>".
type Cache[T any] struct {
	rdb    redis.Cmdable
	log    *slog.Logger
	prefix string
	ttl    time.Duration
}

// New returns a Cache whose entries expire after ttl, which must be positive: Redis keeps
// entries without a TTL forever.
func New[T any](rdb redis.Cmdable, log *slog.Logger, prefix string, ttl time.Duration) *Cache[T] {
	return &Cache[T]{rdb: rdb, log: log, prefix: prefix, ttl: ttl}
}

// Get returns the cached value for key. On a miss it calls load and saves the result. Errors
// from load are returned as they are and never cached, and neither are nil values; Redis errors
// are only logged.
func (c *Cache[T]) Get(ctx context.Context, key string, load func(context.Context) (T, error)) (T, error) {
	var zero T
	if v, ok := c.read(ctx, key); ok {
		return v, nil
	}
	if err := ctx.Err(); err != nil {
		return zero, fmt.Errorf("reading cache: %w", err)
	}
	v, err := load(ctx)
	if err != nil {
		return zero, err
	}
	c.save(ctx, key, v)
	return v, nil
}

// Invalidate drops the entry for key; a missing entry is not an error. On failure it returns
// errs.ErrUnavailable, and the old value can be served until its TTL ends.
func (c *Cache[T]) Invalidate(ctx context.Context, key string) error {
	if err := c.rdb.Del(ctx, c.key(key)).Err(); err != nil {
		return fmt.Errorf("invalidating cache: %w: %w", errs.ErrUnavailable, err)
	}
	return nil
}

func (c *Cache[T]) read(ctx context.Context, key string) (T, bool) {
	var zero, v T
	raw, err := c.rdb.Get(ctx, c.key(key)).Bytes()
	if errors.Is(err, redis.Nil) {
		return zero, false
	}
	if err != nil {
		c.logError(ctx, "cache read failed", key, err)
		return zero, false
	}
	err = json.Unmarshal(raw, &v)
	if err == nil && isNull(raw) {
		err = errNull
	}
	if err != nil {
		c.logError(ctx, "cache entry is corrupt", key, err)
		return zero, false
	}
	return v, true
}

func (c *Cache[T]) save(ctx context.Context, key string, v T) {
	raw, err := json.Marshal(v)
	if err != nil {
		c.logError(ctx, "cache encode failed", key, err)
		return
	}
	if isNull(raw) {
		return
	}
	if err := c.rdb.Set(ctx, c.key(key), raw, c.ttl).Err(); err != nil {
		c.logError(ctx, "cache save failed", key, err)
	}
}

func isNull(raw []byte) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

// logError skips errors caused by the caller giving up: those say nothing about Redis.
func (c *Cache[T]) logError(ctx context.Context, msg, key string, err error) {
	if ctx.Err() != nil {
		return
	}
	c.log.ErrorContext(ctx, msg, "key", c.key(key), "error", err.Error())
}

func (c *Cache[T]) key(key string) string {
	return c.prefix + ":" + key
}
