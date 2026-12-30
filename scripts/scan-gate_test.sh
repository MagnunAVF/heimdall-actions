#!/usr/bin/env bash
# Tests for scripts/scan-gate.sh. Reports are passed on stdin; nothing is scanned.
# Run: bash scripts/scan-gate_test.sh
set -u

here=$(cd "$(dirname "$0")" && pwd)
pass=0 fail=0
# check <name> <want-exit> <want-output-substring> <report> -- <parts...>
check() {
  local name=$1 want_code=$2 want=$3 report=$4 out code
  shift 5
  out=$(printf '%s\n' "$report" | bash "$here/scan-gate.sh" "$@" 2>&1)
  code=$?
  if [ "$code" = "$want_code" ] && [[ "$out" == *"$want"* ]]; then pass=$((pass + 1)); else
    fail=$((fail + 1)); printf 'FAIL %s: exit %s, want %s; output %q, want *%s*\n' "$name" "$code" "$want_code" "$out" "$want"
  fi
}
# report <go result> <npm result>
report() {
  printf '# Security scan\n\n| Part | Result |\n|---|---|\n| go | %s |\n| npm | %s |\n| image postgres:1 | findings |\n' "$1" "$2"
}

check "both clean, images ignored" 0 "" "$(report clean clean)" -- go npm
check "go findings"      1 "go: findings" "$(report findings clean)" -- go npm
check "npm findings"     1 "npm: findings" "$(report clean findings)" -- go npm
check "both reported"    1 "npm: FAILED" "$(report findings FAILED)" -- go npm
check "scan failed"      1 "go: FAILED" "$(report FAILED clean)" -- go npm
check "scan not run"     1 "go: NOT RUN" "$(report 'NOT RUN' clean)" -- go npm
check "only asked parts" 0 "" "$(report clean findings)" -- go
check "part missing from the report" 1 "repo: not in the report" "$(report clean clean)" -- repo
check "empty report"     1 "go: not in the report" "" -- go
# Scanner output follows the table and must not be read as results.
check "row inside scanner output" 1 "go: not in the report" "$(printf '# Security scan\n\n## npm: findings\n\n| go | clean |\n')" -- go
check "no parts"         2 "usage:" "$(report clean clean)" --

if grep -q 'scripts/scan-gate.sh go npm' "$here/../.github/workflows/claude-code-review.yml"; then pass=$((pass + 1)); else
  fail=$((fail + 1)); echo "FAIL the workflow does not gate on go and npm"
fi

echo "scan-gate: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
