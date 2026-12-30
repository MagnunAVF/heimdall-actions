# ENG-18: Fix the known vulnerabilities (plan 1.8)

Status: approved 2026-12-30. Milestone M1, lanes ci, web and deploy.

## Goal

Update Go, `minimatch` and the three Compose images to versions that fix what `make security-scan`
reports. Acceptance: M1 exit criterion 15.

## Updates

| Where | From | To |
|---|---|---|
| `go.mod` (CI installs exactly this version) | 1.27.0 | 1.27.5 |
| `minimatch` (web, development only, transitive) | 11.0.19 | above 11.0.24 |
| Keycloak image | 26.8.1 | 26.8.4 |
| PostgreSQL image | 17.11-alpine | 17.12-alpine |
| Redis image | 8.10.2-alpine | 8.12.2-alpine |

## Tests

No new tests. The scan is the failing test: `scripts/security-scan.sh go npm` must go from findings to
clean. `make check` and `make test-integration` (against the updated stack) guard against regressions.
`scripts/realm_test.sh` names Keycloak 26.8.1 only inside a deliberately bad fixture, so it stays.

## Tasks (one commit each)

1. Plan and milestone update.
2. Go 1.27.5.
3. `minimatch`.
4. Compose images, and the record of what is left.

## Approved decisions

- Vulnerabilities left in the PostgreSQL and Redis images are accepted for now: the newest tags of
  those version lines still have them, and the containers run only locally, on `127.0.0.1`.
- The local stack is updated in place, without `make down`, which would delete its data.

## Result (2026-12-30)

| Part | Before | After |
|---|---|---|
| go | 6 reachable vulnerabilities (with 1.27.4) | clean |
| npm | 1 moderate | clean |
| repo | clean | clean |
| Keycloak | 15 CVEs, 2 critical | clean |
| PostgreSQL | 63 CVEs, 1 critical | 31 CVEs, 1 critical (accepted, see the M1 decisions) |
| Redis | 5 CVEs | 3 CVEs (accepted) |

`make check` and `make test-integration` pass on the updated versions.
