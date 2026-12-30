# ENG-18: Fix the known vulnerabilities (plan 1.8)

Status: approved 2026-12-30. Milestone M1, lanes ci, web and deploy.

## Goal

Update Go, `minimatch` and the three Compose images to versions that fix what `make security-scan`
reports. Acceptance: M1 exit criterion 15.

## Updates

| Where | From | To |
|---|---|---|
| `go.mod` (CI installs exactly this version) | 1.27.0 | 1.27.5 |
| `minimatch` (web, development only, transitive) | 11.0.19 | above 11.0.24, the last version affected by GHSA-p9q2-3w37-w9wr (installed: 11.0.31) |
| Keycloak image | 26.8.1 | 26.8.4 |
| PostgreSQL image | 17.11-alpine | 17.12-alpine |
| Redis image | 8.10.2-alpine | 8.12.2-alpine |

## Tests

The version updates need no new tests. The scan is the failing test: `scripts/security-scan.sh go npm` must go from findings to
clean. `make check` and `make test-integration` (against the updated stack) guard against regressions.
`scripts/realm_test.sh` names Keycloak 26.8.1 only inside a deliberately bad fixture, so it stays.

## Tasks (one commit each)

1. Plan and milestone update.
2. Go 1.27.5.
3. `minimatch`.
4. Compose images, and the record of what is left.
5. The `security-scan` job fails on Go or npm findings (added after review).
6. An `integration` job in CI (added after review).
7. Docs for tasks 5 and 6.

## Approved decisions

- Vulnerabilities left in the PostgreSQL and Redis images are accepted for now: the newest tags of
  those version lines still have them, and the containers run only locally, on `127.0.0.1`.
- The image versions here replace the ones in the ENG-5 plan, which stays as a record of its time.
- Vulnerabilities in Go or npm fail the `security-scan` job, so a fixed one cannot return unnoticed.
  Image findings only warn. `scripts/scan-gate.sh` decides, with its own tests.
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

How this was checked:

- **CVE counts:** `scripts/security-scan.sh images`, which counts HIGH and CRITICAL vulnerabilities that
  have a fix. The `security-scan` job on the pull request reports the same: 31 for PostgreSQL (30 in
  `gosu`, 1 in busybox) and 3 for Redis. Counts change as new CVEs are published.
- **Tests:** `make check` passes locally and in CI. `make test-integration` passes locally against the
  updated stack, and the new `integration` job runs it on every PR.
- **`go.sum`:** the extra changes come from `go mod tidy`, which was not run when ENG-17 added
  `govulncheck`. Running it on dev without the Go update gives the same file.
