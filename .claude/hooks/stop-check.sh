#!/usr/bin/env bash
cd "$CLAUDE_PROJECT_DIR" || exit 0
input=$(cat)
[ "$(echo "$input" | jq -r '.stop_hook_active')" = "true" ] && exit 0

# New files count only when they are code, so stray notes do not start a full check.
new=$(git ls-files --others --exclude-standard -- '*.go' '*.sql' '*.ts' '*.tsx' '*.sh')
git diff --quiet && git diff --cached --quiet && [ -z "$new" ] && exit 0

# Nothing to run without a check target.
grep -q '^check:' Makefile 2>/dev/null || exit 0

if ! out=$(make -s check 2>&1); then
  echo "make check is failing. Fix it before finishing:" >&2
  echo "$out" | tail -40 >&2
  exit 2
fi
