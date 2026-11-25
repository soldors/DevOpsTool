#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/../../../../.." && pwd)"
out="${1:-$root/reports/core/v31/C31-04/checks/rerun}"
mkdir -p "$out"
cd "$root"

CGO_ENABLED=0 go test -json -count=1 ./internal/core/export -run '^TestV31C31' > "$out/export.jsonl"
CGO_ENABLED=0 go test -json -count=1 ./internal/core/result ./internal/adapters/postgres > "$out/result-postgres.jsonl"
OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -tags=live -json -count=1 ./internal/adapters/postgres -run '^TestV31C31ExportLive$' > "$out/export-live.jsonl"
CGO_ENABLED=0 go vet ./internal/core/... ./internal/adapters/postgres > "$out/vet.txt" 2>&1
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o "$out/opstool-amd64.exe" ./cmd/opstool > "$out/build-amd64.txt" 2>&1
CGO_ENABLED=0 GOOS=windows GOARCH=386 go build -trimpath -o "$out/opstool-x86.exe" ./cmd/opstool > "$out/build-x86.txt" 2>&1
sha256sum "$out/opstool-amd64.exe" "$out/opstool-x86.exe" > "$out/build-sha256.txt"

if command -v gcc >/dev/null 2>&1; then
	CGO_ENABLED=1 go test -race -json -count=1 ./internal/core/export -run '^TestV31C31Concurrency$/^C328[1-5]$' > "$out/race.jsonl" 2>&1
else
	printf 'BLOCKED: gcc not found; Race was not executed.\n' > "$out/race-status.txt"
fi
