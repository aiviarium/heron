#!/usr/bin/env bash
# Heron's published site, which aiviarium/specs' Pages workflow builds into
# /heron/ of https://aiviarium.helight.dev/: the spec's site with every lens its docs block builds
# (the user lens at the root, then contributor/ and explore/) and its agent export
# under agents/ with llms.txt at the root.
#
#   scripts/pages.sh <out dir>
#
# The spec package must be set up first (scripts/spec-setup.sh, with or
# without HERON_SPECS_DIR).
#
# The root is the spec heron.lock pins, the latest. Each spec version that a
# release of heron implements also gets its build under v/<version>/: the
# spec at its tag in the specs repository, so the version switch can open the docs of
# the release a reader uses. The releases are heron's published GitHub
# releases (gh), or the v*+build* tags of the repository without gh;
# HERON_PAGES_RELEASES lists them instead, as "0.6.0+build1 0.7.0+build1",
# and "none" builds the root alone.
#
# A released version's build is the docs.tar.gz attached to the newest
# release of heron that implements it, which the release workflow builds
# once (scripts/docs-build.sh), so a released build stays as it was
# released. A release without one, made before that, has its build
# generated here by the heron built here, or, when this heron no longer
# reads that spec, by that release's heron, built from its tag.
# HERON_PAGES_REBUILD=1 generates every version here instead of unpacking.
# Every build's version switch reads the root's versions.json, so an older
# build offers the versions released after it.
set -euo pipefail
[ $# -eq 1 ] || { echo "usage: scripts/pages.sh <out dir>" >&2; exit 2; }
mkdir -p "$1"
out=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
root=$PWD
heron_repo=https://github.com/aiviarium/heron
specs_repo=https://github.com/aiviarium/specs

spec=$(go run ./internal/core/fixtures/specdir -docs)
bin=$root/.heron/bin
mkdir -p "$bin"
go build -o "$bin/heron" ./cmd/heron

rm -rf "$out"/*

# The generator writes .heron/docs under the directory it runs in.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# heron's releases, newest first.
releases=${HERON_PAGES_RELEASES-}
if [ -z "$releases" ]; then
  if command -v gh >/dev/null && gh auth status >/dev/null 2>&1; then
    releases=$(gh release list --repo aiviarium/heron --exclude-drafts --limit 200 --json tagName --jq '.[].tagName')
  else
    releases=$(git ls-remote --tags --refs "$heron_repo" 'v*' | sed 's|.*refs/tags/||' | grep '+' | sort -rV)
  fi
fi
[ "$releases" = none ] && releases=

# Each spec version once, built by the newest release that implements it.
declare -A newest=()
order=()
for r in $releases; do
  r=${r#v}
  case $r in *+*) ;; *) continue ;; esac
  v=${r%%+*}
  if [ -z "${newest[$v]:-}" ]; then newest[$v]=$r; order+=("$v"); fi
done

for v in "${order[@]}"; do
  dir=$work/build-$v
  mkdir -p "$dir/.heron/docs"
  if [ "${HERON_PAGES_REBUILD:-}" != 1 ] && command -v gh >/dev/null && gh auth status >/dev/null 2>&1 &&
    gh release download "v${newest[$v]}" --repo aiviarium/heron --pattern docs.tar.gz --dir "$dir" 2>/dev/null; then
    tar -C "$dir/.heron/docs" -xzf "$dir/docs.tar.gz"
    mkdir -p "$work/.heron/docs/v"
    cp -r "$dir/.heron/docs" "$work/.heron/docs/v/$v"
    echo "pages: v/$v/, released with heron ${newest[$v]}"
    continue
  fi
  rm -rf "$dir/.heron"
  src=$work/spec-$v
  # The docs package's own tag, or the repository's from before the specs
  # and their docs had folders of their own.
  if git clone -q --depth 1 --branch "heron/docs/v$v" "$specs_repo" "$src" 2>/dev/null; then
    entry=$src/heron/docs
  elif git clone -q --depth 1 --branch "v$v" "$specs_repo" "$src" 2>/dev/null; then
    entry=$src/heron
  else
    echo "pages: the specs repository has no tag heron/docs/v$v or v$v, which heron ${newest[$v]} implements" >&2; exit 1
  fi
  mkdir -p "$dir"
  if ! (cd "$dir" && "$bin/heron" generate --entry "$entry" docs >/dev/null 2>"$dir.log"); then
    echo "pages: this heron can't generate the spec $v ($(head -1 "$dir.log")); generating it with heron ${newest[$v]}"
    h=$work/heron-${newest[$v]}
    git clone -q --depth 1 --branch "v${newest[$v]}" "$heron_repo" "$h"
    (cd "$h" && go build -o "$h/bin/heron" ./cmd/heron)
    rm -rf "$dir/.heron"
    (cd "$dir" && "$h/bin/heron" generate --entry "$entry" docs >/dev/null)
  fi
  mkdir -p "$work/.heron/docs/v"
  cp -r "$dir/.heron/docs" "$work/.heron/docs/v/$v"
  echo "pages: v/$v/, the spec $v that heron ${newest[$v]} implements"
done

# The root lists the builds under v/ in its versions.json, which every
# build's version switch reads.
(cd "$work" && "$bin/heron" generate --entry "$spec" docs >/dev/null)
cp -r "$work/.heron/docs/." "$out/"

test -f "$out/index.html"
for d in contributor explore; do
  if grep -q "lenses" "$spec/index.heron"; then test -f "$out/$d/index.html"; fi
done
test -f "$out/agents/INDEX.md"
grep -q '](agents/INDEX.md)' "$out/llms.txt"
for v in "${order[@]}"; do
  test -f "$out/v/$v/index.html"
  grep -q "\"$v\"" "$out/versions.json"
done
echo "$out: $(find "$out" -maxdepth 1 -name '*.html' | wc -l | tr -d ' ') pages in the default lens, $(find "$out" -mindepth 2 -name '*.html' -not -path "$out/v/*" | wc -l | tr -d ' ') in the others, $(find "$out/agents" -name '*.md' | wc -l | tr -d ' ') agent files, released builds: ${order[*]:-none}"
