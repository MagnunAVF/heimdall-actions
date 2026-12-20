# ENG-7: Fiber API skeleton: config, health, graceful shutdown (plan 1.2a)

Status: approved 2026-12-20. Milestone M1, lane api.

## Goal

Add `cmd/api` (config, flags, wiring only) and `internal/api` (Fiber v3 app, routes,
middleware): `GET /healthz`, a `GET /readyz` stub, slog request logging, recover middleware that
turns panics into 500, and graceful shutdown on SIGTERM/SIGINT within 5 s. Unit tests use
`app.Test`; only the shutdown tests open a loopback listener.

## Public API

`internal/api`:

```go
type Options struct {
    Logger *slog.Logger // required
}

// New builds the app: request id, request logging, recover, JSON error handler, routes.
func New(opts Options) *fiber.App

// Serve runs app on ln until ctx is done, then shuts down gracefully, waiting at most timeout
// for in-flight requests. nil on a clean shutdown; an error wrapping context.DeadlineExceeded
// when the timeout runs out.
func Serve(ctx context.Context, app *fiber.App, ln net.Listener, timeout time.Duration) error
```

`Options` is a struct so ENG-8 (JWT) and ENG-14 (readiness checks) add fields without changing
the signature.

| Route | Response |
|---|---|
| `GET /healthz` | 200 `{"status":"ok"}` |
| `GET /readyz` | 200 `{"status":"ready"}` (stub; real checks in ENG-14) |
| unknown route | 404 `{"error":"not found"}` |
| panic in a handler | 500 `{"error":"internal server error"}`; panic text only in the log |

Middleware, in order: Fiber `requestid` (`X-Request-ID`), a slog request logger (`method`,
`path`, `status`, `latency_ms`, `request_id`; info below 500, error from 500; the path only,
never the query string, which may carry tokens), then Fiber `recover`.

`cmd/api`:

```go
func main() // signal.NotifyContext(SIGTERM, SIGINT) → run → exit 1 on error
func run(ctx context.Context, args []string, lookup config.LookupFunc, stderr io.Writer) error
```

| Setting | Env | Flag | Default |
|---|---|---|---|
| Listen address | `HEIMDALL_API_ADDR` | `-addr` (wins over env) | `:8081` (Keycloak has 8080) |
| Log level | `HEIMDALL_LOG_LEVEL` | none | `info` |
| Shutdown timeout | `HEIMDALL_SHUTDOWN_TIMEOUT` | none | `5s` |

`run` validates config, listens with `net.ListenConfig`, logs `listening` with the bound `addr`,
calls `Serve`, and logs `shutdown complete`.

## Tests

`internal/api/api_test.go` (`app.Test`, no network; logs captured as JSON):

| # | Case | Expected |
|---|---|---|
| 1 | `GET /healthz` | 200, `{"status":"ok"}` |
| 2 | `GET /readyz` | 200, `{"status":"ready"}` |
| 3 | `POST /healthz` | 405 |
| 4 | Unknown route | 404 JSON error |
| 5 | Handler panics | 500 generic body, no panic text; error log with the panic and `request_id` |
| 6 | Request log line | method, path, status, latency_ms, request_id; level INFO |
| 7 | 5xx | logged at ERROR |
| 8 | Query string | `GET /healthz?token=s3cret` logs path `/healthz`; no `s3cret` in the log |
| 9 | Request id | `X-Request-ID` in the response equals the logged `request_id` |

`internal/api/serve_test.go` (loopback `127.0.0.1:0`):

| # | Case | Expected |
|---|---|---|
| 10 | Cancel while idle | nil in under 1 s |
| 11 | Cancel with a request in flight | request completes with 200; nil |
| 12 | Handler outlives the timeout (200 ms) | error wrapping `DeadlineExceeded` after about the timeout |

`cmd/api/main_test.go`:

| # | Case | Expected |
|---|---|---|
| 13 | `HEIMDALL_LOG_LEVEL=loud` | error naming the variable; no listen |
| 14 | Bad `HEIMDALL_SHUTDOWN_TIMEOUT` | error naming the variable |
| 15 | Unknown flag | error |
| 16 | Unlistenable address | error |
| 17 | Serve `/healthz` (200), then cancel; address from `-addr`, from `HEIMDALL_API_ADDR`, and `-addr` winning over an invalid env value | nil in under 5 s; `shutdown complete` logged |

## Tasks

1. Docs: this plan and the M1 Decisions lines.
2. `internal/api` routes and middleware (tests 1–9).
3. `Serve` with graceful shutdown (tests 10–12).
4. `cmd/api` config, flags and wiring (tests 13–17); `make check` green.

## Approved decisions

- 2026-12-20: Shutdown tests use a loopback listener on `127.0.0.1:0` (no fasthttp in-memory
  listener, which would make fasthttp a direct dependency).
- 2026-12-20: The API listens on `:8081` by default; Keycloak owns 8080. ENG-11's Vite proxy
  targets 8081.
- 2026-12-20: `HEIMDALL_SHUTDOWN_TIMEOUT` is configurable, default 5 s.
- 2026-12-20: Request logging is our own slog middleware, not Fiber's `logger` middleware.
