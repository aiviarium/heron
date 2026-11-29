#!/usr/bin/env bash
# Tags a release of heron at the current commit of main, after checking it's
# ready: what .github/workflows/release.yml checks again, and builds and
# publishes from, when the tag is pushed. docs/RELEASING.md has the steps
# around it.
#
#   scripts/release.sh          checks, then makes the annotated tag v<version>
#   scripts/release.sh --check  checks only
#
# The version is internal/core/version's Version. It makes the tag locally
# and prints the command that pushes it; pushing is what releases.
set -euo pipefail
cd "$(dirname "$0")/.."
only_check=false
case "${1:-}" in
  "") ;;
  --check) only_check=true ;;
  *) echo "usage: scripts/release.sh [--check]" >&2; exit 2 ;;
esac

fail() { echo "release: $*" >&2; exit 1; }

version=$(sed -n 's/^var Version = "\(.*\)"$/\1/p' internal/core/version/version.go)
[ -n "$version" ] || fail "no Version in internal/core/version/version.go"
tag=v$version
echo "release: heron $version, tag $tag"

[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || fail "not on main"
[ -z "$(git status --porcelain --untracked-files=no)" ] || fail "the checkout has uncommitted changes"
git fetch -q origin main --tags
[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || fail "main isn't origin/main: pull or push first"
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
  fail "$tag exists already: raise Version in internal/core/version/version.go (the build counter after +) and commit it"
fi

ref=$(grep '"github.com/aiviarium/specs/specifications/heron"' heron.lock | sed -E 's/.*ref = "([^"]*)".*/\1/')
[[ $ref =~ ^(specifications/heron/)?v[0-9] ]] || fail "heron.lock pins the spec at '$ref', not a released tag: tag specifications/heron/vX.Y.Z and docs/heron/vX.Y.Z in aiviarium/specs, then scripts/spec-setup.sh --update and commit heron.lock"
echo "release: the spec at $ref"

go test ./internal/core/version/ >/dev/null || fail "internal/core/version's test fails: Version and heron.lock's spec version disagree"

# CI's status for this commit, when gh can tell.
if command -v gh >/dev/null && gh auth status >/dev/null 2>&1; then
  sha=$(git rev-parse HEAD)
  conclusion=$(gh run list --workflow ci.yml --commit "$sha" --event push --json conclusion,status \
    --jq 'map(select(.status == "completed")) | .[0].conclusion // "none"')
  [ "$conclusion" = success ] || fail "CI on $sha: $conclusion (wait for it to pass)"
  echo "release: CI passed on $sha"
else
  echo "release: gh isn't signed in, so CI's status isn't checked"
fi

if $only_check; then
  echo "release: ready to tag $tag"
  exit 0
fi
git tag -a "$tag" -m "Heron $version"
echo "release: tagged $tag; push it to release:"
echo "  git push origin $tag"
