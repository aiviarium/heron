#!/usr/bin/env bash
# The docs of the spec heron.lock pins, built once by the heron in this
# checkout and packed as one archive, which the release workflow attaches to
# the release as docs.tar.gz. scripts/pages.sh unpacks it under v/<version>/
# instead of building that version again, so a released build stays as it
# was released.
#
#   scripts/docs-build.sh <out.tar.gz>
#
# The spec package must be set up first (scripts/spec-setup.sh).
set -euo pipefail
[ $# -eq 1 ] || { echo "usage: scripts/docs-build.sh <out.tar.gz>" >&2; exit 2; }
out=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
cd "$(dirname "$0")/.."
spec=$(go run ./internal/core/fixtures/specdir -docs)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go build -o "$work/heron" ./cmd/heron
(cd "$work" && ./heron generate --entry "$spec" docs >/dev/null)
test -f "$work/.heron/docs/index.html"
tar -C "$work/.heron/docs" -czf "$out" .
echo "docs-build: $out, $(tar -tzf "$out" | grep -c '\.html$') pages"
