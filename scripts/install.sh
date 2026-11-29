#!/bin/sh
# Installs a released heron binary, without Go or a checkout:
#
#   curl -fsSL https://raw.githubusercontent.com/aiviarium/heron/main/scripts/install.sh | sh
#
# It downloads the archive for this machine from the GitHub release, checks
# it against the release's SHA256SUMS and puts `heron` in the install
# directory. Settings, from the environment:
#
#   HERON_VERSION      the release to install, as 0.6.0+build1 (default: the latest)
#   HERON_INSTALL_DIR  where heron goes (default: ~/.local/bin)
#   HERON_BASE_URL     where the release assets are, in place of GitHub's
#                      (for mirrors and for testing; ignores HERON_VERSION)
#
# Linux and macOS, amd64 and arm64. On Windows, take heron-windows-<arch>.zip
# from the release page.
set -eu

repo=aiviarium/heron
dir=${HERON_INSTALL_DIR:-$HOME/.local/bin}

fail() { echo "install: $*" >&2; exit 1; }

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "no release for $(uname -s): build from source (see the README)" ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "no release for $(uname -m): build from source (see the README)" ;;
esac

if [ -n "${HERON_BASE_URL:-}" ]; then
  base=$HERON_BASE_URL
elif [ -n "${HERON_VERSION:-}" ]; then
  # The tag is v<version>; its + is escaped in the URL.
  base=https://github.com/$repo/releases/download/v$(printf %s "${HERON_VERSION#v}" | sed 's/+/%2B/g')
else
  base=https://github.com/$repo/releases/latest/download
fi

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
else
  fail "needs curl or wget"
fi
if command -v sha256sum >/dev/null 2>&1; then
  sha() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
  sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  fail "needs sha256sum or shasum"
fi

name=heron-$os-$arch
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "install: $base/$name.tar.gz"
fetch "$base/$name.tar.gz" "$tmp/$name.tar.gz" || fail "couldn't download $base/$name.tar.gz"
fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS" || fail "couldn't download $base/SHA256SUMS"
want=$(awk -v f="$name.tar.gz" '$2 == f { print $1 }' "$tmp/SHA256SUMS")
[ -n "$want" ] || fail "SHA256SUMS lists no $name.tar.gz"
[ "$(sha "$tmp/$name.tar.gz")" = "$want" ] || fail "$name.tar.gz doesn't match its SHA256SUMS entry"

tar -C "$tmp" -xzf "$tmp/$name.tar.gz"
mkdir -p "$dir"
# Replaced in one step, so a running heron keeps its old binary.
cp "$tmp/$name/heron" "$dir/.heron.new"
chmod 0755 "$dir/.heron.new"
mv -f "$dir/.heron.new" "$dir/heron"

echo "install: $dir/heron"
"$dir/heron" version
case :$PATH: in
  *":$dir:"*) ;;
  *) echo "install: $dir isn't on PATH; add it, as: export PATH=\"$dir:\$PATH\"" ;;
esac
