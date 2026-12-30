#!/usr/bin/env bash
# Keeps CLAUDE.md honest: the make targets it names exist, and its Architecture section matches the
# directories in the repository. Run: bash scripts/docs_test.sh
set -u

root=$(cd "$(dirname "$0")/.." && pwd)
doc="$root/CLAUDE.md"
pass=0 fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL $*"; }

targets=$(grep -oE '`make [a-z][a-z-]*' "$doc" | sed 's/`make //' | sort -u)
[ -n "$targets" ] || bad "CLAUDE.md names no make target"
for t in $targets; do
  if grep -qE "^$t:" "$root/Makefile"; then ok; else bad "CLAUDE.md names make $t, which does not exist"; fi
done

# paths <heading>: the directories listed under "### <heading>", as "- a, b → text".
paths() {
  awk -v h="### $1" '$0 == h { f = 1; next } /^##/ { f = 0 } f && /^- .* → / { sub(/^- /, ""); sub(/ → .*/, ""); gsub(/, /, "\n"); print }' "$doc"
}
exists=$(paths "What exists") planned=$(paths "Planned")
[ -n "$exists" ] || bad "no packages under \"What exists\""
[ -n "$planned" ] || bad "no packages under \"Planned\""
for p in $exists; do
  if [ -d "$root/$p" ]; then ok; else bad "$p is listed as existing but is missing"; fi
done
for p in $planned; do
  if [ ! -e "$root/$p" ]; then ok; else bad "$p exists but is still listed as planned"; fi
done
# Nothing that landed is left out.
for d in "$root"/cmd/*/ "$root"/internal/*/ "$root"/infra/*/; do
  d=${d#"$root"/} d=${d%/}
  if grep -qxF "$d" <<<"$exists"; then ok; else bad "$d is not listed under \"What exists\""; fi
done

echo "docs: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
