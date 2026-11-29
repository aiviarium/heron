#!/usr/bin/env bash
# Builds the release archives of heron for every platform it ships on, as
# .github/workflows/release.yml publishes them, into one directory:
#
#   heron-<os>-<arch>.tar.gz   (heron-windows-<arch>.zip on Windows)
#   SHA256SUMS
#
# Each archive holds the binary, the README and the licenses. The names carry
# no version, so the latest release's assets have stable URLs
# (releases/latest/download/heron-linux-amd64.tar.gz) and scripts/install.sh
# can find them. The binary says its version: `heron version`.
#
#   scripts/dist.sh <dir>
#
# Needs Go alone: heron is pure Go and cross-compiles with CGO off. Every
# binary is stamped as scripts/build.sh stamps one, with the commit (-dirty
# when the checkout has changes) and the build time in UTC.
set -euo pipefail
cd "$(dirname "$0")/.."
[ $# = 1 ] || { echo "usage: scripts/dist.sh <dir>" >&2; exit 2; }
out=$1
mkdir -p "$out"
out=$(cd "$out" && pwd)

platforms=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64)

pkg=github.com/aiviarium/heron/internal/core/version
commit=unknown
if git rev-parse --git-dir >/dev/null 2>&1; then
  commit=$(git rev-parse HEAD)
  if [ -n "$(git status --porcelain --untracked-files=no 2>/dev/null)" ]; then commit="$commit-dirty"; fi
fi
built=$(date -u +%Y-%m-%dT%H:%M:%SZ)

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

for p in "${platforms[@]}"; do
  os=${p%/*} arch=${p#*/}
  name=heron-$os-$arch
  exe=heron
  [ "$os" = windows ] && exe=heron.exe
  dir=$stage/$name
  mkdir -p "$dir"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X $pkg.Commit=$commit -X $pkg.Built=$built" \
    -o "$dir/$exe" ./cmd/heron
  cp README.md LICENSE-APACHE LICENSE-MIT "$dir/"
  if [ "$os" = windows ]; then
    (cd "$stage" && rm -f "$out/$name.zip" && zip -qr "$out/$name.zip" "$name")
    echo "dist: $name.zip"
  else
    tar -C "$stage" -czf "$out/$name.tar.gz" --owner=0 --group=0 "$name"
    echo "dist: $name.tar.gz"
  fi
done

(cd "$out" && sha256sum heron-*.tar.gz heron-*.zip > SHA256SUMS)
echo "dist: SHA256SUMS"
