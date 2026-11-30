#!/usr/bin/env bash
# Sparrow's test vectors, as heron pins them.
#
#   scripts/sparrow-vectors.sh --check            fetch Sparrow at the pinned commit and
#                                                 fail when a vendored vector file differs
#   scripts/sparrow-vectors.sh --update <commit>  move the pin to <commit>: rewrite the pin
#                                                 file, fetch the vectors into a folder
#                                                 named for it and show what changed
#
# The pin lives in one place, internal/core/rpc/sparrowschema/testdata/sparrow.pin
# ("<repository URL> <commit>"); the vectors sit beside it in sparrow-<short commit>/.
# Moving the pin is a deliberate change in a commit of its own.
set -euo pipefail
cd "$(dirname "$0")/.."

testdata=internal/core/rpc/sparrowschema/testdata
pin=$testdata/sparrow.pin
files=(schema.json admin.json status.json)

usage() { sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'; }

read -r repo commit <"$pin"
dir=$testdata/sparrow-${commit:0:7}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# fetch <commit>: a shallow fetch of the repository at one commit into $tmp/sparrow.
fetch() {
  git init -q "$tmp/sparrow"
  git -C "$tmp/sparrow" fetch -q --depth 1 "$repo" "$1"
  git -C "$tmp/sparrow" checkout -q FETCH_HEAD
}

case "${1:-}" in
--check)
  fetch "$commit"
  status=0
  for f in "${files[@]}"; do
    if ! diff -q "$tmp/sparrow/test-vectors/$f" "$dir/$f" >/dev/null; then
      echo "$dir/$f differs from test-vectors/$f of $repo at $commit"
      status=1
    fi
  done
  [ $status = 0 ] && echo "the vendored vectors match $repo at ${commit:0:7}"
  exit $status
  ;;
--update)
  [ -n "${2:-}" ] || { usage >&2; exit 2; }
  fetch "$2"
  new=$(git -C "$tmp/sparrow" rev-parse HEAD)
  newdir=$testdata/sparrow-${new:0:7}
  if [ "$newdir" != "$dir" ]; then git mv "$dir" "$newdir" 2>/dev/null || mv "$dir" "$newdir"; fi
  for f in "${files[@]}"; do cp "$tmp/sparrow/test-vectors/$f" "$newdir/$f"; done
  sed -i "s/$commit/$new/" "$newdir/README.md"
  echo "$repo $new" >"$pin"
  git diff --stat -- "$testdata" || true
  echo "pinned $repo at $new; run go test ./internal/core/rpc/sparrowschema/ and commit the move on its own"
  ;;
*)
  usage
  [ "${1:-}" = -h ] || [ "${1:-}" = --help ] || exit 2
  ;;
esac
