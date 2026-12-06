#!/usr/bin/env bash
# Runs every local check: Go format, vet, and tests, then web lint, tests, and
# build, then the API contract drift check, then a binary build.
set -euo pipefail

# Run from the repository root, wherever the script starts.
cd "$(dirname "${BASH_SOURCE[0]}")/.."

# Go files that gofmt would change; the list must be empty.
unformatted="$(gofmt -l cmd internal test web)"
if [ -n "$unformatted" ]; then
  echo "gofmt: these files need formatting:" >&2
  echo "$unformatted" >&2
  exit 1
fi

go vet ./...
go test ./... -count=1

# Web checks run in web/; the generators rewrite the committed API files.
(
  cd web
  bun install --frozen-lockfile
  bun run gen
  bun run lint
  bun run test
  bun run build
)

# Drift check (TDS 11): generation and the build must not change committed files.
git diff --exit-code -- web/openapi.json web/src/api/gen web/src/routeTree.gen.ts

# Temporary directory that holds the test binary; it is removed on exit.
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
go build -o "$out/signalbox" ./cmd/signalbox
echo "all checks passed"
