#!/usr/bin/env bash
# Tests for scripts/pr-comment.sh. A fake `gh` serves canned comments and logs every write, so this
# never talks to GitHub. Run: bash scripts/pr-comment_test.sh
set -u

here=$(cd "$(dirname "$0")" && pwd)
script="$here/pr-comment.sh"
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT

mkdir -p "$tmp/bin"
cat >"$tmp/bin/gh" <<'EOF'
#!/usr/bin/env bash
write="" body=""
for a in "$@"; do
  case "$a" in PATCH | POST) write=$a ;; body=@*) body=${a#body=@} ;; esac
done
if [ -z "$write" ]; then
  [ -n "${FAKE_LIST_FAIL:-}" ] && { echo "gh: HTTP 403" >&2; exit 1; }
  cat "$FAKE_COMMENTS"
else
  [ -n "${FAKE_WRITE_FAIL:-}" ] && { echo "gh: HTTP 502" >&2; exit 1; }
  echo "$write $(grep -oE 'issues/[^ ]+' <<<"$*" | head -1)" >>"$FAKE_LOG"
  cp "$body" "$FAKE_BODY"
fi
EOF
chmod +x "$tmp/bin/gh"
export FAKE_COMMENTS="$tmp/comments.json" FAKE_LOG="$tmp/log" FAKE_BODY="$tmp/body"
echo "No findings" >"$tmp/report.md"
: >"$tmp/empty.md"
head -c 90000 /dev/zero | tr '\0' 'x' >"$tmp/huge.md"

pass=0 fail=0
# check <name> <want-exit> <want-writes> <want-stderr-substring> -- <args...>
check() {
  local name=$1 want_code=$2 want=$3 want_err=$4
  shift 5
  local code got err
  : >"$FAKE_LOG"; : >"$FAKE_BODY"
  PATH="$tmp/bin:$PATH" bash "$script" "$@" >/dev/null 2>"$tmp/stderr"
  code=$?
  got=$(cat "$FAKE_LOG") err=$(cat "$tmp/stderr")
  if [ "$code" = "$want_code" ] && [ "$got" = "$want" ] &&
    { [ -z "$want_err" ] || [[ "$err" == *"$want_err"* ]]; }; then
    pass=$((pass + 1))
  else
    fail=$((fail + 1))
    printf 'FAIL %s\n  exit:   got %s want %s\n  writes: got %q want %q\n  stderr: got %q want *%s*\n' \
      "$name" "$code" "$want_code" "$got" "$want" "$err" "$want_err"
  fi
}
is() { if [ "$2" = "$3" ]; then pass=$((pass + 1)); else fail=$((fail + 1)); echo "FAIL $1: got $2 want $3"; fi; }

echo '[]' >"$FAKE_COMMENTS"
check "first run creates"   0 "POST issues/9/comments" "" -- reviewer 9 "$tmp/report.md"
is "body starts with the marker" "$(head -1 "$FAKE_BODY")" "<!-- review-agent: reviewer -->"
is "body has the report"         "$(tail -1 "$FAKE_BODY")" "No findings"

cat >"$FAKE_COMMENTS" <<'EOF'
[{"id": 1, "user": {"login": "someone"}, "body": "<!-- review-agent: reviewer -->\nquoted by a person"},
 {"id": 2, "user": {"login": "github-actions[bot]"}, "body": "<!-- review-agent: qa-reviewer -->\nqa"},
 {"id": 3, "user": {"login": "github-actions[bot]"}, "body": "<!-- review-agent: reviewer -->\nold"}]
EOF
check "second run updates its own"  0 "PATCH issues/comments/3" "" -- reviewer 9 "$tmp/report.md"
check "another agent, own comment"  0 "PATCH issues/comments/2" "" -- qa-reviewer 9 "$tmp/report.md"
check "agent without a comment yet" 0 "POST issues/9/comments"  "" -- security-reviewer 9 "$tmp/report.md"
# gh --paginate prints one array per page.
printf '%s\n' '[{"id": 7, "user": {"login": "x"}, "body": "hi"}]' \
  '[{"id": 8, "user": {"login": "github-actions[bot]"}, "body": "<!-- review-agent: reviewer -->\nold"}]' >"$FAKE_COMMENTS"
check "comment on the second page"  0 "PATCH issues/comments/8" "" -- reviewer 9 "$tmp/report.md"
check "report over GitHub's limit"  0 "PATCH issues/comments/8" "" -- reviewer 9 "$tmp/huge.md"
is "long report is cut" "$([ "$(wc -c <"$FAKE_BODY")" -le 65536 ] && grep -c 'Report cut' "$FAKE_BODY")" 1

check "empty report"   1 "" "empty"  -- reviewer 9 "$tmp/empty.md"
check "missing report" 1 "" "empty"  -- reviewer 9 "$tmp/none.md"
check "unknown agent"  2 "" "usage:" -- nobody 9 "$tmp/report.md"
check "bad PR number"  2 "" "usage:" -- reviewer 9x "$tmp/report.md"
check "no arguments"   2 "" "usage:" --
FAKE_LIST_FAIL=1 check "listing fails" 1 "" "HTTP 403" -- reviewer 9 "$tmp/report.md"
FAKE_WRITE_FAIL=1 check "posting fails" 1 "" "HTTP 502" -- reviewer 9 "$tmp/report.md"

echo "pr-comment: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
