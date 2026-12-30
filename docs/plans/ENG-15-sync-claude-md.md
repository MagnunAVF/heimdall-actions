# ENG-15: Sync CLAUDE.md, re-verify the hooks and close M1 (plan 1.6)

Status: approved 2026-12-30. Milestone M1, lane tooling (plus ci for the Makefile and scripts).

## Goal

Bring CLAUDE.md, the Makefile and the hooks in line with what M1 landed, and close the milestone.

## Changes

| File | Change |
|---|---|
| `CLAUDE.md` | M1 done, M2 next. Only commands that exist. Architecture split into what exists and what is planned |
| `Makefile` | The five "skip" branches are removed, so a missing input fails |
| `.github/workflows/ci.yml` | The two matching `if: hashFiles(...)` conditions are removed |
| `.claude/hooks/stop-check.sh` | Also runs when the only changes are new code files (`.go`, `.sql`, `.ts`, `.tsx`, `.sh`) |
| `.claude/hooks/after-edit.sh` | Outdated "until M1" comments removed; same behaviour |
| `scripts/check-citations.sh` | A missing path is reported only when its folder exists in the repository or the path starts with a dot; anything else is a library file |
| `claude-code-review.yml` | The banner says "not found in this repository"; an empty report is posted with a note, and so is one whose citations could not be checked |
| `.claude/review-rules.md` | Uneven lines re-wrapped |
| `docs/milestones/M1.md` | ENG-16 added to the table, decisions, and the result of each exit criterion |

## Tests

| Test file | Case | Expected |
|---|---|---|
| `hooks_test.sh` (new rows) | `.go` file with a lint error, using the real `golangci-lint` | Exit 2, error shown |
| | Clean `.go` file | Exit 0 |
| | Changed file, `make check` passes or fails | It ran; exit 0, or exit 2 with the output |
| | Only a new `.go` file; only a new `.txt` file | It runs; it does not |
| | No changes | It does not run |
| `makefile_test.sh` (5 rows changed) | `generate`, `generate-check`, `web-check`, `up`, `down` with a missing input | Fails, no "skip:" |
| `check-citations_test.sh` (new rows) | `net/http/server.go:3012`, `golang.org/x/net/http2/frame.go:20` | Not flagged |
| | `internal/poll/fd_unix.go:55`, `cmd/go/internal/load/pkg.go:100`; `internal/store/nope.go:3` | Not flagged; flagged |
| `agents_test.sh` (new rows) | PR text as `pull_request['title']` or `toJSON(...)`; banner wording; empty report; failing citation check | Caught; present; handled; posted with a note |
| `docs_test.sh` (new) | Every `make` target in CLAUDE.md exists | Pass |
| | Every package listed as existing is there, and no planned one is | Pass |

## Tasks (one commit each)

1. Plan.
2. Hooks and their tests.
3. Makefile, CI and their tests.
4. Citation fix.
5. CLAUDE.md, its test, and closing M1.
6. The two "Should fix" findings of the QA agent on PR #40.

## Approved decisions

- The citation fix found by the QA agent on PR #39 is included here as its own task. An invented
  folder is no longer flagged, which is better than a warning over a correct finding. The first
  version looked only at the first folder; after PR #40's review it looks at the whole folder path,
  because Go's own library also has `internal/` and `cmd/`.
- The five `makefile_test.sh` rows that expect "skip:" change, because this issue removes the skips.
  The setup creates the input files, and the fake tools fail when an input is missing.
- `stop-check.sh` also runs for new code files, although the issue does not ask for it.
