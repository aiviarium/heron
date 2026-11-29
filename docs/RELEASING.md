# Releasing heron

A release is a tag `v<version>` on `main`. Pushing it runs
`.github/workflows/release.yml`, which checks, builds and publishes the
GitHub release. The version is `Version` in
`internal/core/version/version.go`: the spec version, then the build
counter after `+`, as `0.6.0+build1`.

## Before a release

- **The spec released.** `heron.lock` pins the spec at a tag (`ref =
  "heron/spec/v0.7.0"`), not at `main`. A release built against an
  unreleased spec claims a spec version nobody can install. To release the
  spec, tag the spec package and its docs package in aiviarium/specs at the
  same commit, then push the tags:

  ```sh
  git tag -a heron/spec/v0.7.0 -m "Heron spec 0.7.0"
  git tag -a heron/docs/v0.7.0 -m "Heron docs 0.7.0"
  git push origin heron/spec/v0.7.0 heron/docs/v0.7.0
  ```

  Tag `authoring/spec` too when the guide changed; with no tag of
  its own it resolves to the newest plain `v0` tag. Then move the pins here
  and commit them:

  ```sh
  scripts/spec-setup.sh --update   # pins each folder's newest v0 tag
  git add heron.lock && git commit -m "Pin the spec at 0.7.0"
  ```

- **The version.** `Version` starts with the version of the spec that
  `heron.lock` pins (`internal/core/version`'s test checks this). For the
  first build of a spec version it's `<spec>+build1`, and each later release
  of the same spec version raises the counter. A new spec version starts at
  `+build1` again. A pre-release has its part before the `+`, as
  `0.7.0-rc.1+build1`. It's published as a GitHub pre-release, which `latest`
  and `scripts/install.sh` skip.

- **CI green** on the commit.

## Cutting it

```sh
scripts/release.sh --check    # on main, clean, the same as origin, tag unused,
                              # the spec pinned at a tag, CI passed
scripts/release.sh            # the same checks, then the annotated tag
git push origin v0.6.0+build1
```

To rehearse first, run the Release workflow by hand (Actions > Release >
Run workflow) on any branch. It runs every step except publishing and
uploads the archives as the run's `dist` artifact. `scripts/dist.sh <dir>`
builds the same archives locally.

## The release workflow

1. **verify**: the tag is `v` + `Version`, it's on `main`, and heron.lock
   pins the spec at a tag.
2. **check**: all of `ci.yml` on the tagged commit, with the spec installed
   from heron.lock the way a user's project installs it, not from a
   checkout. Its vscode lane packages `heron.vsix`.
3. **build**: `scripts/dist.sh` cross-compiles `heron` for linux, darwin
   and windows on amd64 and arm64 (pure Go, CGO off), stamped with the
   commit and build time, into `heron-<os>-<arch>.tar.gz` (`.zip` on
   Windows) and `SHA256SUMS`. The linux/amd64 binary must report the version
   and a clean commit, and check a small tree. `scripts/docs-build.sh` builds
   the docs of the spec `heron.lock` pins as `docs.tar.gz`.
4. **publish**: the GitHub release `v<version>`, with the archives,
   `docs.tar.gz`, `SHA256SUMS` and `heron.vsix`, install instructions and the
   generated notes of the commits since the last release.

The asset names have no version in them, so
`releases/latest/download/heron-linux-amd64.tar.gz` always names the latest
release, and `scripts/install.sh` relies on it.

## After it

Raise `Version` to the next build, as `0.6.0+build2`, in the first change
that's meant for the next release. The docs site, aiviarium/specs' Pages, unpacks
the release's `docs.tar.gz` under `/heron/v/<version>/` and adds it to the
docs' version switch. It picks the release up in its daily build, or right
away when the release workflow has the `SPECS_PAGES_TOKEN` secret, a token
that may run aiviarium/specs' workflows. That build isn't generated again later, so it keeps the
theme it was released with; `HERON_PAGES_REBUILD=1 scripts/pages.sh` generates
every version again with the current heron.
