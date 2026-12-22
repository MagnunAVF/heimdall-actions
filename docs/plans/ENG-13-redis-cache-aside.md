# ENG-13: Redis cache-aside layer (plan 1.5)

Status: approved 2026-12-22. Milestone M1, lane store.

## Goal

Add `internal/cache`: the go-redis client constructor, a generic cache-aside helper and typed
caches for the image whitelist and project roles, on top of the ENG-10 `Store`. ENG-14 wires
them into `cmd/api`; their HTTP consumers come in M2. Acceptance: M1 exit criterion 8.

## Public API

```go
// package cache (internal/cache)

// NewClient parses redisURL and sets short timeouts. It does not connect.
func NewClient(redisURL string) (*redis.Client, error)

func New[T any](rdb redis.Cmdable, log *slog.Logger, prefix string, ttl time.Duration) *Cache[T]
func (c *Cache[T]) Get(ctx context.Context, key string, load func(context.Context) (T, error)) (T, error)
func (c *Cache[T]) Invalidate(ctx context.Context, key string) error

func NewAllowedImages(rdb redis.Cmdable, src ImageSource, log *slog.Logger, ttl time.Duration) *AllowedImages
func (c *AllowedImages) List(ctx context.Context) ([]store.AllowedImage, error)
func (c *AllowedImages) Invalidate(ctx context.Context) error

func NewProjectRoles(rdb redis.Cmdable, src RoleSource, log *slog.Logger, ttl time.Duration) *ProjectRoles
func (c *ProjectRoles) Get(ctx context.Context, projectID, userID uuid.UUID) (store.ProjectRole, error)
func (c *ProjectRoles) Invalidate(ctx context.Context, projectID, userID uuid.UUID) error
```

- `store.Store` satisfies `ImageSource` and `RoleSource`.
- Keys: `heimdall:v1:allowed-images`, `heimdall:v1:project-role:<project>:<user>`. Change the
  version when a cached type changes shape.
- Defaults: `DefaultAllowedImagesTTL` 5 m, `DefaultProjectRoleTTL` 1 m.
- Reads fail open: a Redis error or a corrupt entry is logged and the source answers. Source
  errors are returned and never cached.
- A read that overlaps an invalidation can store the old value again; the TTL bounds how long.

## Tests

| Area | Case | Expected |
|---|---|---|
| Client | valid URL | address, password and DB are set |
| | invalid URL | `errs.ErrInvalidInput`, password not in the error |
| Generic | miss | source called once, saved with the TTL |
| | hit | source not called |
| | TTL expires | source called again |
| | invalidate | next read calls the source |
| | invalidate a missing key | no error |
| | Redis down on read | source value, error logged |
| | save fails | source value, error logged |
| | Redis down on invalidate | `errs.ErrUnavailable` |
| | corrupt JSON | miss, logged, overwritten |
| | source fails | error returned, nothing cached |
| | context cancelled | context error |
| Images | miss, hit, invalidate | list unchanged after the JSON round trip |
| | empty whitelist | cached as an empty list |
| Roles | miss, hit, invalidate | other users and projects unaffected |
| | not a member | `errs.ErrNotFound`, not cached |
| Integration | Compose Redis | miss, hit, TTL, invalidate, fallback on an unreachable port |

Unit tests use miniredis and a fake source. The integration test uses logical database 15 of the
Compose Redis; `REDIS_URL` overrides the default.

## Tasks

1. Docs: the required-checks and login-check gaps in the M1 plan.
2. Docs: this plan and the M1 Decisions line.
3. `NewClient` and the generic `Cache`, unit tests first.
4. `AllowedImages` and `ProjectRoles`, unit tests first.
5. Integration test against the Compose Redis.

## Approved decisions

- 2026-12-22: TTL defaults are 5 minutes for images and 1 minute for roles. If an invalidation
  fails, a removed member keeps access at most until the TTL ends.
- 2026-12-22: `NewClient` does not ping, so the API can start without Redis; `/readyz` reports it
  (ENG-14).
- 2026-12-22: A failed invalidation returns an error instead of only logging it.
- Dependencies: `redis/go-redis/v9` and `alicebob/miniredis/v2`, both on the approved M1 list.
