#!/usr/bin/env bash
# Fail unless the named parts of a security-scan.sh report are clean. Used by
# .github/workflows/claude-code-review.yml.
#
#   scripts/scan-gate.sh go npm <scan.md
#
# Problems are printed as GitHub Actions errors, so the workflow step needs nothing else.
#
# Exit codes: 0 all clean; 1 a part has findings, did not finish or is missing; 2 usage error.
set -euo pipefail

[ $# -gt 0 ] || { echo "scan-gate: usage: $(basename "$0") <part>... <report" >&2; exit 2; }
# Only the summary table counts; scanner output starts at the first "## ".
table=$(sed '/^## /,$d')
code=0
for part in "$@"; do
  result=$(awk -F ' *[|] *' -v p="$part" '$2 == p { print $3; exit }' <<<"$table")
  [ "$result" = clean ] && continue
  echo "::error::security-scan is not clean: $part: ${result:-not in the report}"
  code=1
done
exit "$code"
