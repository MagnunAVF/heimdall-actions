# ENG-8: Keycloak JWT middleware and route protection (plan 1.2b)

Status: approved 2026-12-20. Milestone M1, lane api.

## Goal

Verify Keycloak access tokens (jwx v3) and protect the API: every `/api/v1/*` route requires a
valid bearer token, `/healthz` and `/readyz` stay open. The JWKS is fetched from Keycloak,
cached, refreshed periodically and on an unknown `kid` (rate-limited). Verified claims go into
the request context and `GET /api/v1/me` returns them. Acceptance: M1 exit criterion 5.

The existing ENG-7 tests expect `/nope` → 404 without a token and routes added to the app after
`api.New` to be reachable, so protection is on the `/api/v1` group, not global. Unknown
`/api/v1/*` paths return 401 without a valid token, so route names do not leak.

## Public API

`internal/api/auth` (no Fiber imports):

```go
type Config struct {
    Issuer             string           // required; exact `iss` to accept
    Audience           string           // required; `aud` must contain it ("heimdall-api")
    JWKSURL            string           // default: Issuer + "/protocol/openid-connect/certs"
    ClockSkew          time.Duration    // default 30s, applied to exp/nbf/iat
    RefreshInterval    time.Duration    // default 10m: re-fetch on next use once older
    MinRefreshInterval time.Duration    // default 15s: rate limit for unknown-kid refreshes
    HTTPClient         *http.Client     // default: 5s timeout
    Now                func() time.Time // tests; default time.Now
    Logger             *slog.Logger     // optional; warnings on failed refreshes
}

type Claims struct {
    Subject           string    `json:"sub"`
    Issuer            string    `json:"iss"`
    Audience          []string  `json:"aud"`
    AuthorizedParty   string    `json:"azp,omitempty"`
    ExpiresAt         time.Time `json:"exp"`
    IssuedAt          time.Time `json:"iat"`
    PreferredUsername string    `json:"preferred_username,omitempty"`
    Email             string    `json:"email,omitempty"`
    Name              string    `json:"name,omitempty"`
    Roles             []string  `json:"roles"` // realm_access.roles
}

func NewVerifier(cfg Config) (*Verifier, error) // errs.ErrInvalidInput on bad config; no I/O
func (v *Verifier) Verify(ctx context.Context, raw string) (Claims, error)
func DefaultJWKSURL(issuer string) string // issuer + "/protocol/openid-connect/certs"

const DefaultClockSkew, DefaultRefreshInterval, DefaultMinRefreshInterval // 30s, 10m, 15s
```

`internal/api/auth/authtest` (test-only helpers, shared by the `auth` and `api` tests):
`NewKey`, `NewJWKS` (an `httptest` JWKS that counts fetches, rotates keys with `SetKeys` and
fails with `SetDown`), `Claims`, `Sign` and `SignWith` (hand-built compact JWS, so tests can
forge `alg: none`, HS256 and RS512 tokens).

`Verify` errors wrap `errs.ErrUnauthorized` with a reason from a fixed set (`malformed`,
`algorithm`, `unknown kid`, `signature`, `expired`, `not yet valid`, `issuer`, `audience`,
`missing exp`, `missing sub`, `invalid claims`); jwx error text is dropped, so no token content
reaches errors or logs. `errs.ErrUnavailable` when the JWKS cannot be fetched and no keys are
cached. Order: parse the JWS header, reject any `alg` but RS256, look up the key by `kid`
(forced refresh at most once per `MinRefreshInterval`), verify signature and claims.

The key source is a lazy cache on top of `jwk.Parse` over the configured HTTP client: a mutex,
no background goroutine. Every fetch attempt, failed or not, counts toward
`MinRefreshInterval`, so neither bad tokens nor a down Keycloak make the API hammer the JWKS
endpoint. A failed refresh keeps the cached keys. Only RSA keys with `use` unset or `sig` are
used; any other key under the token's `kid` counts as an unknown kid.

`internal/api`:

```go
type TokenVerifier interface {
    Verify(ctx context.Context, raw string) (auth.Claims, error)
}
type Options struct {
    Logger   *slog.Logger
    Verifier TokenVerifier // nil = fail closed: every /api/v1 request gets 401
}
func ClaimsFrom(c fiber.Ctx) (auth.Claims, bool)
```

HTTP:

| Route | Auth | Response |
|---|---|---|
| `GET /healthz`, `GET /readyz` | none | unchanged |
| `GET /api/v1/me` | Bearer | 200, verified claims as JSON |
| `/api/v1/*`, bad or missing token | | 401 `{"error":"unauthorized"}`, `WWW-Authenticate: Bearer realm="heimdall"` (plus `error="invalid_token"` when a header was sent) |
| `/api/v1/*`, JWKS unreachable, nothing cached | | 503 `{"error":"service unavailable"}` |

The scheme is case-insensitive; the token must be a single field. Every 401 has the same body;
the reason is logged (`"auth rejected"`, `reason`, `request_id`). On success the request log
line gets `sub` and nothing else from the token.

`cmd/api` config: `HEIMDALL_OIDC_ISSUER` (default `http://localhost:8080/realms/heimdall`),
`HEIMDALL_OIDC_AUDIENCE` (`heimdall-api`), `HEIMDALL_OIDC_JWKS_URL` (derived from the issuer),
`HEIMDALL_OIDC_CLOCK_SKEW` (`30s`). Startup does not wait for Keycloak.

## Tests

`internal/api/auth` (local RSA keys, `httptest` JWKS server that counts fetches, rotates keys and
can go down):

1. Valid RS256 token → claims (sub, aud, roles, preferred_username).
2. `aud` array containing `heimdall-api` → ok.
3. Expired beyond skew → `expired`.
4. Expired 10 s ago, within the 30 s skew → ok.
5. `nbf` in the future beyond skew → `not yet valid`.
6. Wrong `iss` → `issuer`. 7. Wrong `aud` → `audience`.
8. Missing `exp` / missing `sub` → Unauthorized.
9. Unknown `kid` → exactly one extra JWKS fetch, then `unknown kid`.
10. Two unknown-`kid` tokens back to back → only one forced fetch.
11. Key rotation (new key appears in the JWKS) → refresh, then ok.
12. Signed by another key under a known `kid` → `signature`.
13. `alg: none`, HS256 with the public key as secret, RS512 → `algorithm`.
14. Malformed (`abc`, two segments, bad base64) → `malformed`.
15. JWKS down, nothing cached → `errs.ErrUnavailable`.
16. JWKS down, stale keys cached → keeps them, ok.
17. JWKS older than `RefreshInterval` → re-fetched on next use.
18. `NewVerifier` without issuer or audience → `errs.ErrInvalidInput`.

`internal/api` (real `Verifier` against the `httptest` JWKS):

1. `/healthz`, `/readyz` without a token → 200.
2. `/api/v1/me` valid → 200 with the claims.
3. No Authorization header → 401 + `WWW-Authenticate: Bearer`.
4. Malformed header (`Basic x`, `Bearer`, `Bearer a b`, `tok`) → 401.
5. `bearer <valid>` → 200.
6. Expired, wrong iss, wrong aud, unknown kid, bad signature, `alg none`, HS256 → 401, same body.
7. `/api/v1/nope` without / with a token → 401 / 404.
8. JWKS unreachable → 503.
9. `Options.Verifier` nil → 401.
10. Logs never contain the raw token, email, preferred_username or name; the request log has
    `sub` on success and the rejection has `reason`.

`cmd/api` (`cmd/api/oidc_test.go`): OIDC defaults and env overrides; a bad or negative
`HEIMDALL_OIDC_CLOCK_SKEW`, a relative issuer and a non-http JWKS URL are config errors
before listening; a running server answers 401 on `/api/v1/*` with an unreachable issuer. An
empty variable means unset (the `config` package convention), so an empty
`HEIMDALL_OIDC_AUDIENCE` falls back to `heimdall-api`.

Integration (`//go:build integration`, `test/integration/api/`): a real `alice` token through the
code + PKCE flow; `/api/v1/me` 200 with `sub` and `aud` containing `heimdall-api`; no token 401;
tampered signature 401; `/healthz` 200.

## Tasks

1. docs: this plan and the M1 Decisions line.
2. `internal/api/auth`: verifier and JWKS key source (adds `lestrrat-go/jwx/v3`).
3. `internal/api`: middleware, `/api/v1` group, `/me`.
4. `cmd/api`: OIDC config and wiring.
5. Integration test against the Compose Keycloak.

## Approved decisions

1. `/api/v1` group protection, not global; unknown `/api/v1/*` → 401.
2. A nil `Verifier` fails closed (401); `cmd/api` always sets one.
3. The verifier lives in `internal/api/auth` (api lane).
4. Own lazy key source instead of `jwk.Cache` (deterministic tests, rate-limited unknown-kid
   refresh).
5. Startup does not wait for Keycloak; JWKS unreachable with nothing cached → 503.
6. Defaults: skew 30 s, refresh 10 m, forced refresh at most every 15 s; env names above.
7. `sub` and `exp` are required.
8. The PKCE login helper is copied into `test/integration/api/`; the deploy lane's
   `test/integration/keycloak/` is untouched.
9. `/me` returns the `Claims` fields above.
