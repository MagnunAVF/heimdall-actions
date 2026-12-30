#!/usr/bin/env bash
# Look for known vulnerabilities, committed secrets and unsafe infrastructure files, and print a
# Markdown report. Needs the network, so it is not part of `make check`.
#
#   scripts/security-scan.sh             # everything
#   scripts/security-scan.sh go npm      # only some parts
#
#   go      govulncheck: Go modules and the standard library, only where our code calls them
#   npm     npm audit: packages in web/package-lock.json
#   repo    Trivy: dependencies, secrets and misconfigured Dockerfiles or Kubernetes files
#   images  Trivy: every image in infra/local/docker-compose.yml
#
# Trivy lists only HIGH and CRITICAL vulnerabilities that have a fix. All parts run at once. A
# part that could not run is reported as NOT RUN or FAILED, never as clean.
#
# Exit codes: 0 all clean; 1 findings; 2 usage error; 3 no findings, but some part did not finish.
set -uo pipefail

GO=${GO:-go} NPM=${NPM:-npm} DOCKER=${DOCKER:-docker}
# Pinned by digest: Trivy releases 0.69.4 to 0.69.6 were malicious (CVE-2026-33634).
trivy_image=ghcr.io/aquasecurity/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36

cd "$(dirname "$0")/.." || exit 3
[ $# -gt 0 ] || set -- go npm repo images
for part in "$@"; do
  case "$part" in
    go | npm | repo | images) ;;
    *) echo "security-scan: usage: $(basename "$0") [go] [npm] [repo] [images]" >&2; exit 2 ;;
  esac
done
wants() { case " $parts " in *" $1 "*) return 0 ;; esac; return 1; }
parts="$*"

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

# result <file> <name> <clean|findings|FAILED|NOT RUN>: <file> orders the report.
result() { printf '%s\n' "$2" >"$out/$1.name"; printf '%s\n' "$3" >"$out/$1.result"; }

scan_go() {
  command -v "$GO" >/dev/null || { result 01 go "NOT RUN"; echo "go is not installed" >"$out/01.txt"; return; }
  "$GO" tool govulncheck ./cmd/... ./internal/... >"$out/01.raw" 2>&1
  local code=$?
  # One example trace per vulnerability is enough.
  sed -E '/^ +#([2-9]|[1-9][0-9]+): /d' "$out/01.raw" >"$out/01.txt"
  case $code in 0) result 01 go clean ;; 3) result 01 go findings ;; *) result 01 go FAILED ;; esac
}

scan_npm() {
  command -v "$NPM" >/dev/null || { result 02 npm "NOT RUN"; echo "npm is not installed" >"$out/02.txt"; return; }
  (cd web && "$NPM" audit --json) >"$out/02.raw" 2>"$out/02.err"
  # npm exits 1 both for findings and for errors, so the report itself decides.
  local total
  total=$(jq -e '.metadata.vulnerabilities.total' "$out/02.raw" 2>/dev/null) || {
    cat "$out/02.raw" "$out/02.err" >"$out/02.txt"; result 02 npm FAILED; return
  }
  jq -r '.vulnerabilities | to_entries[] | .key as $name | .value |
    "\(.severity)  \($name) \(.range)  fix available: \(.fixAvailable != false)",
    (.via[] | if type == "object" then "    \(.title) \(.url)" else "    through \(.)" end)' \
    "$out/02.raw" >"$out/02.txt"
  if [ "$total" = 0 ]; then result 02 npm clean; else result 02 npm findings; fi
}

trivy() {
  "$DOCKER" run --rm -v heimdall-trivy-cache:/root/.cache -v "$PWD:/repo:ro" -w /repo "$trivy_image" "$@"
}

# trivy_summary <json>: one line per finding. A secret is shown by location only, never by value.
trivy_summary() {
  jq -r '[.Results[]?] as $r |
    ([$r[].Vulnerabilities[]?] | group_by([.VulnerabilityID, .InstalledVersion, .FixedVersion])[] |
      "\(.[0].Severity) \(.[0].VulnerabilityID) \(map(.PkgName) | unique | join(", ")) \(.[0].InstalledVersion) -> \(.[0].FixedVersion) \(.[0].Title // "")"),
    ($r[] | .Target as $t | .Secrets[]? | "\(.Severity) \(.RuleID) \($t):\(.StartLine) \(.Title)"),
    ($r[] | .Target as $t | .Misconfigurations[]? | "\(.Severity) \(.ID) \($t):\(.CauseMetadata.StartLine // 1) \(.Title)")' "$1"
}

# scan_trivy <file> <name> <trivy args...>
scan_trivy() {
  local file=$1 name=$2 code
  shift 2
  if [ "$db" = ok ]; then
    # The memory backend lets scans share the database volume without waiting for its lock.
    trivy "$@" >"$out/$file.raw" 2>"$out/$file.err"
    code=$?
    trivy_summary "$out/$file.raw" >"$out/$file.txt" 2>>"$out/$file.err" || code=1
  else
    cp "$out/db.err" "$out/$file.err"
    code=1
  fi
  case $code in
    0) result "$file" "$name" clean ;;
    10) result "$file" "$name" findings ;;
    *) cat "$out/$file.err" >>"$out/$file.txt"; result "$file" "$name" FAILED ;;
  esac
}

scan_with_trivy() {
  if ! "$DOCKER" info >/dev/null 2>&1; then
    if wants repo; then result 03 repo "NOT RUN"; echo "Docker is not available" >"$out/03.txt"; fi
    if wants images; then result 04 images "NOT RUN"; echo "Docker is not available" >"$out/04.txt"; fi
    return
  fi
  local db=ok n=10 image
  local flags=(--cache-backend memory --skip-db-update --exit-code 10 --severity "HIGH,CRITICAL"
    --ignore-unfixed --no-progress --format json)
  trivy image --download-db-only --no-progress >"$out/db.err" 2>&1 || db=failed
  if wants repo; then
    scan_trivy 03 repo fs "${flags[@]}" --scanners "vuln,misconfig,secret" \
      --skip-dirs '**/node_modules' --skip-dirs .claude/worktrees --skip-files '**/.env' . &
  fi
  if wants images; then
    for image in $(sed -nE 's/^[[:space:]]*image:[[:space:]]*//p' infra/local/docker-compose.yml | sort -u); do
      scan_trivy "$n" "image $image" image "${flags[@]}" --scanners vuln "$image" &
      n=$((n + 1))
    done
  fi
  wait
}

if wants go; then scan_go & fi
if wants npm; then scan_npm & fi
if wants repo || wants images; then scan_with_trivy & fi
wait

findings="" incomplete=""
printf '# Security scan\n\n| Part | Result |\n|---|---|\n'
for f in "$out"/*.result; do
  r=$(cat "$f")
  echo "| $(cat "${f%.result}.name") | $r |"
  case "$r" in clean) ;; findings) findings=1 ;; *) incomplete=1 ;; esac
done
for f in "$out"/*.result; do
  [ "$(cat "$f")" = clean ] && continue
  printf '\n## %s: %s\n\n```text\n' "$(cat "${f%.result}.name")" "$(cat "$f")"
  cat "${f%.result}.txt"
  printf '```\n'
done
[ -n "$findings" ] && exit 1
[ -n "$incomplete" ] && exit 3
exit 0
