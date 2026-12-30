#!/usr/bin/env bash
# Tests for scripts/review-diff.sh. Every case runs in a throwaway git repo with a fake origin/dev
# ref. The main check compares each numbered line with that line of the real file.
# Run: bash scripts/review-diff_test.sh
set -u

here=$(cd "$(dirname "$0")" && pwd)
script="$here/review-diff.sh"
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
repo="$tmp/repo" out="$tmp/out"

g() { git -C "$repo" -c user.name=t -c user.email=t@t "$@"; }
pass=0 fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL $*"; }

# run <name> <want-exit> [args...]: leaves the output in $out.
run() {
  local name=$1 want=$2 code
  shift 2
  (cd "$repo" && bash "$script" "$@") >"$out" 2>"$tmp/err"
  code=$?
  if [ "$code" = "$want" ]; then ok; else bad "$name: exit $code, want $want ($(cat "$tmp/err"))"; fi
}
has() { if grep -qxF -- "$2" "$out"; then ok; else bad "$1: no line \"$2\" in: $(cat "$out")"; fi; }
hasnt() { if grep -qF -- "$2" "$out"; then bad "$1: found \"$2\""; else ok; fi; }

# numbers_match <name> <want-count>: every numbered line equals that line of its file.
numbers_match() {
  local name=$1 want=$2 file="" line n text count=0
  while IFS= read -r line; do
    if [[ "$line" =~ ^===\ (.*)\ \([^\(]*\)$ ]]; then file=${BASH_REMATCH[1]}; continue; fi
    [[ "$line" =~ ^\ *([0-9]+)\ \|[\ +](.*)$ ]] || continue
    n=${BASH_REMATCH[1]} text=${BASH_REMATCH[2]} count=$((count + 1))
    [ "$(sed -n "${n}p" "$repo/$file")" = "$text" ] || { bad "$name: $file:$n is not \"$text\""; return; }
  done <"$out"
  if [ "$count" = "$want" ]; then ok; else bad "$name: $count numbered lines, want $want: $(cat "$out")"; fi
}

mkdir -p "$repo" && git -C "$repo" init -q -b dev
seq -f 'line %g' 1 200 >"$repo/long.txt"
printf 'a\nb\nc\n' >"$repo/small.txt"
printf 'gone 1\ngone 2\n' >"$repo/deleted.txt"
seq -f 'keep %g' 1 30 >"$repo/old name.txt"
printf '\000\001' >"$repo/pic.bin"
g add . && g commit -qm base && g update-ref refs/remotes/origin/dev HEAD && g checkout -qb feat/x

run "nothing changed" 3
run "unexpected argument" 2 full

# Two distant hunks, the first of which shifts the second.
sed -i.bak -e '20i\
inserted' -e '150s/.*/changed 150/' "$repo/long.txt" && rm "$repo/long.txt.bak"
printf 'new 1\n++ looks like a header\n-- so does this\nnew 4\n' >"$repo/with space.txt"
g add . && g commit -qm one
run "hunks and new file" 0
numbers_match "hunks and new file" 18
has "inserted line"     "   20 |+inserted"
has "shifted line"      "  151 |+changed 150"
has "deleted line has no number" "      |-line 150"
has "status of a change"   "=== long.txt (changed)"
has "status of a new file" "=== with space.txt (new file)"
has "content that looks like +++" "    2 |+++ looks like a header"
has "content that looks like ---" "    3 |+-- so does this"

# Removing "-- x" gives a diff line that starts with "---".
g update-ref refs/remotes/origin/dev HEAD
printf 'new 1\nnew 4' >"$repo/with space.txt"
g rm -q deleted.txt && g mv "old name.txt" renamed.txt
printf '\000\002' >"$repo/pic.bin"
g add . && g commit -qm two
run "delete, rename, binary" 0
has "removed header-like line" "      |--- so does this"
has "status of a deleted file" "=== deleted.txt (deleted)"
has "lines of a deleted file"  "      |-gone 1"
has "status of a rename"       "=== renamed.txt (renamed from old name.txt)"
has "status of a binary"       "=== pic.bin (binary)"
hasnt "no-newline marker is dropped" "No newline"

# Uncommitted work counts; untracked files are named so the agent reads them.
g update-ref refs/remotes/origin/dev HEAD
printf 'a\nB\nc\n' >"$repo/small.txt"
echo x >"$repo/untracked.txt"
run "uncommitted" 0
has "uncommitted change" "    2 |+B"
has "untracked file"     "=== untracked.txt (untracked, read the file)"
numbers_match "uncommitted" 3

# User settings must not change the format.
g config diff.noprefix true && g config color.ui always && g config diff.mnemonicPrefix true
run "user git settings" 0
has "user git settings" "=== small.txt (changed)"

g update-ref -d refs/remotes/origin/dev
run "base missing" 1
REVIEW_BASE=dev run "REVIEW_BASE override" 0

echo "review-diff: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
