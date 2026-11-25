#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/../../../../.." && pwd)"
out="${1:-$root/reports/core/v31/C31-05/checks/rerun}"
mkdir -p "$out"
cd "$root"
started=$(date +%s)

CGO_ENABLED=0 go test -json -count=1 ./internal/core/exec ./internal/core/export -run '^TestV31C31Lifecycle$|^TestV31C31EndToEnd$' > "$out/targeted.jsonl"
CGO_ENABLED=0 go test -json -count=1 ./internal/core/... ./internal/adapters/postgres > "$out/core-tests.jsonl"
OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -tags=live -json -count=1 ./internal/adapters/postgres -run '^TestV31C31(PermissionsLive|RuntimeLive|E2ELive)$' > "$out/live.jsonl"
CGO_ENABLED=0 go vet ./internal/core/... ./internal/adapters/postgres > "$out/vet.txt" 2>&1
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o "$out/opstool-amd64.exe" ./cmd/opstool > "$out/build-amd64.txt" 2>&1
CGO_ENABLED=0 GOOS=windows GOARCH=386 go build -trimpath -o "$out/opstool-x86.exe" ./cmd/opstool > "$out/build-x86.txt" 2>&1
sha256sum "$out/opstool-amd64.exe" "$out/opstool-x86.exe" > "$out/build-sha256.txt"

if command -v gcc >/dev/null 2>&1; then
	if CGO_ENABLED=1 go test -race -json -count=1 ./internal/core/exec ./internal/core/export -run '^TestV31C31Lifecycle$|^TestV31C31EndToEnd$' > "$out/race-amd64.jsonl" 2>&1; then
		printf 'PASS\n' > "$out/race-amd64-status.txt"
	else
		printf 'BLOCKED: amd64 Race build or execution failed.\n' > "$out/race-amd64-status.txt"
	fi
elif command -v zig >/dev/null 2>&1; then
	if CC="zig cc" CGO_ENABLED=1 go test -race -json -count=1 ./internal/core/exec ./internal/core/export -run '^TestV31C31Lifecycle$|^TestV31C31EndToEnd$' > "$out/race-amd64-zig.jsonl" 2>&1; then
		printf 'PASS\n' > "$out/race-amd64-status.txt"
	else
		printf 'BLOCKED: zig cc Race link failed.\n' > "$out/race-amd64-status.txt"
	fi
else
	printf 'BLOCKED: no C compiler found.\n' > "$out/race-amd64-status.txt"
fi

if CGO_ENABLED=0 GOARCH=386 go test -race -json -count=1 ./internal/core/exec -run '^TestV31C31Lifecycle$' > "$out/race-386.jsonl" 2>&1; then
	printf 'UNEXPECTED_PASS\n' > "$out/race-386-status.txt"
else
	printf 'BLOCKED: windows/386 Race unsupported.\n' > "$out/race-386-status.txt"
fi

elapsed=$(( $(date +%s) - started ))
printf 'elapsed_seconds=%s\n' "$elapsed" > "$out/timing.txt"
printf 'script_lines=%s\n' "$(wc -l < "$0")" >> "$out/timing.txt"
