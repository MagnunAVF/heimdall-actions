# ENG-20: Keep login and cache reads safe when Keycloak or Redis misbehave (plan 1.10)

Status: approved 2026-12-30. Milestone M1, lanes api and store.

## Goal

Fix two problems from the first full review. While Keycloak answers slowly, every authenticated
request waits, even when its key is cached (measured: 2.9 s with a 3 s response). And a `null` in
Redis is accepted as a cached value.

## Design

Login keys (`internal/api/auth/keys.go`):

- The lock does not cover the network call. One fetch runs at a time.
- A request whose key is cached never waits for a fetch that another request started.
- Requests that need the new keys wait for the running fetch instead of starting their own.
- The fetch does not use the request's context, so a cancelled request does not abort it. It is
  limited to 5 s.
- Still at most one attempt per `MinRefreshInterval` (15 s).

Cache (`internal/cache/cache.go`):

- A stored `null` is logged as corrupt, the source answers, and the entry is replaced.
- `null` is never written to Redis.

No change to public functions, settings or dependencies.

## Tests (existing ones do not change)

| File | Case | Expected |
|---|---|---|
| `verifier_test.go` | Cached key while another request's fetch hangs: unknown key, and 10-minute refresh | Answers without waiting |
| | Several requests with a new key during one fetch | One fetch; all succeed |
| | First request cancelled during the fetch | The next request succeeds |
| | A waiting request is cancelled | It returns promptly; the others succeed |
| | Fetch fails while others wait on a cold start | All get "unavailable"; one attempt |
| | Fetch fails while requests with an unknown key wait and other keys are cached | All get 401; one attempt; the cached keys are kept |
| | Keycloak never answers | Everyone is answered after 5 s (simulated clock) |
| `cache_test.go` | `null` stored in Redis | Logged; the source answers; entry replaced |
| | The source returns a nil value | Returned, not saved |
| `typed_test.go` | `null` for the image list and for a project role | List never nil; role from the store |

## Tasks (one commit each)

1. Milestone plan and roadmap.
2. This plan.
3. Login keys.
4. Cache.
5. Stronger tests after the QA review of PR #43.

## Approved decisions

- The request that starts the 10-minute refresh still waits for it, up to 5 s if Keycloak hangs.
  Avoiding that needs a background goroutine, which ENG-8 ruled out. For the same reason, a
  cancelled request that started a fetch waits until the fetch ends.
- A request cancelled while it waits for a fetch gets 503, not 401, even when other keys are cached:
  its key was never fully checked.
