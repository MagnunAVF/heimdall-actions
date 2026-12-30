# ENG-21: Make manual reviews readable with gh and update the workflow tools (plan 1.11)

Status: approved 2026-12-30. Milestone M1, lanes ci and tooling.

## Goal

Clean up what the first manual full review showed about the workflows: its reports existed only on
the web summary page, three actions targeted the deprecated Node.js 20, and `claude.yml` used
floating tool versions next to a token with write access.

## Changes

| Area | Change |
|---|---|
| `claude-code-review.yml` | Each report is also printed to the job log, with workflow commands switched off around it. Anything before the report's `## ... review:` heading is dropped; without a heading everything is kept |
| All workflows | `checkout` v7.0.1, `setup-go` v7.1.0, `setup-node` v7.2.0, pinned by SHA. All run on Node.js 24 |
| `claude.yml` | Go version from `go.mod` |
| `ci.yml`, `claude.yml` | Node.js version from the new `web/.node-version` |
| `docs/milestones/M1.md`, `CLAUDE.md` | The manual full review is recorded; M1 is done, M2 is next |

## Tests

| File | Case | Expected |
|---|---|---|
| `agents_test.sh` (new rows) | Normal report | In the log and on the summary page |
| | Report containing `::error::` or `::add-mask::` | Printed between the stop and resume markers |
| | Two runs | Different random markers |
| | Text before the heading | Removed |
| | Report without a heading | Kept in full |
| `actions-pinned_test.sh` (new rows) | A Go or Node.js version that is not exact, such as `stable`, `lts/*`, `26` or `1.x` | Caught; none in the real workflows |
| | A workflow names a version file that does not exist | Caught |
| | `web/.node-version` | An exact version that meets the minimum in `package.json` |

Final check on GitHub after pushing: a small manual review from the branch, read with `gh`.

Result (2026-12-30): run 52698234246 reviewed two files, and `gh run view --log` shows its whole report.
No job of that run or of PR #44 warns about Node.js 20 any more.

## Tasks (one commit each)

1. Plan.
2. Reports in the log.
3. Action and tool versions.
4. M1 record.
5. Stricter version check after the QA review of PR #44.

## Approved decisions

- Node.js is pinned to 26.15.1, the newest long-term support release. CI ran 26.15.0 before.
- Dropping text before the heading is included, although the issue does not ask for it.

## Limits

- `claude.yml` always runs from dev, so it can only be tried after merging, with an `@claude` comment.
- No offline test can tell when the Node.js version of an action becomes deprecated.
