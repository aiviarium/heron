<h1><a href="https://github.com/aiviarium/heron"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/aiviarium/.github/main/brand/lockups/lockup-heron-text.svg">
  <img src="https://raw.githubusercontent.com/aiviarium/.github/main/brand/lockups/lockup-heron-text-light.svg" alt="Heron" height="56">
</picture></a></h1>

[![CI](https://github.com/aiviarium/heron/actions/workflows/ci.yml/badge.svg)](https://github.com/aiviarium/heron/actions/workflows/ci.yml)
[![Pages](https://github.com/aiviarium/heron/actions/workflows/pages.yml/badge.svg)](https://github.com/aiviarium/heron/actions/workflows/pages.yml)

**Docs:** [aiviarium.github.io/heron](https://aiviarium.github.io/heron/), the spec it
implements in its three lenses (for the developers who use Heron at the root,
[/contributor/](https://aiviarium.github.io/heron/contributor/) for the people who work on
Heron and [/explore/](https://aiviarium.github.io/heron/explore/) for the whole tree), its
agent export for agents at [/agents/](https://aiviarium.github.io/heron/agents/INDEX.md)
(with [/llms.txt](https://aiviarium.github.io/heron/llms.txt)).

The implementation of Heron: the `heron` binary, its standard packages, the
docs theme and the VS Code extension. What Heron does is specified apart from this repository, in
[aiviarium/heron-specs](https://github.com/aiviarium/heron-specs).

## Install

Each release on the [releases page](https://github.com/aiviarium/heron/releases)
has `heron` for Linux, macOS and Windows, on amd64 and arm64, with
`SHA256SUMS` and the VS Code extension, `heron.vsix`. On Linux or macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/aiviarium/heron/main/scripts/install.sh | sh
```

installs the latest release to `~/.local/bin`, after checking its checksum;
`HERON_VERSION=0.6.0+build1` picks a release and `HERON_INSTALL_DIR` the
directory. On Windows, unpack `heron-windows-amd64.zip` and put `heron.exe`
on `PATH`. The binary has the standard packages built in: a project needs
`heron` and Git, for the packages it imports from Git, and nothing else.

In another project's CI, pin the release so its checks don't change under it:

```sh
curl -fsSL https://raw.githubusercontent.com/aiviarium/heron/main/scripts/install.sh | HERON_VERSION=0.6.0+build1 sh
echo "$HOME/.local/bin" >> "$GITHUB_PATH"
```

With Go, `go install github.com/aiviarium/heron/cmd/heron@main` builds the
tip of `main`. Go ignores the release tags, whose `+build` part is build
metadata to it, so it can't install a release by its version.

Before 1.0 a release can change the language and the standard packages in
ways that break a tree that checked before: pin one, and read its notes
before moving to the next.

## Build from source and try it

You need Git and Go 1.24.7 or newer to build `heron`. The checks and the
VS Code extension also need Node.js 22, with corepack running the pnpm
version `web/package.json` pins (10.28.0) for the docs theme; nothing else
is installed globally.

`std/sparrow` binds apis to [Sparrow](https://github.com/aiviarium/sparrow); Go takes
Sparrow's module from the Go proxy, at the commit `go.mod` pins, for its schema package
and canonical CBOR.

```sh
git clone https://github.com/aiviarium/heron.git
cd heron
scripts/build.sh            # checks the prerequisites and writes bin/heron
                            # (or: make build)
bin/heron version           # heron 0.6.0+build1, the spec version, commit, build time
```

Put it on your `PATH`, or install it:

```sh
export PATH="$PWD/bin:$PATH"     # for this shell
make install                     # or: copies bin/heron to ~/.local/bin (PREFIX=… to change)
```

`go install ./cmd/heron` also works, without `scripts/build.sh`: it builds
the same binary, but `heron version` reports the commit and build time Go
recorded, or `unknown`.

Try it on an example:

```sh
cd examples/petstore
heron check .                    # the tree checks clean: no output, exit 0
heron lint .                     # the lints and the spec-aware prose checks
heron generate docs              # the documentation site, in .heron/docs/
heron generate agents            # the spec as Markdown for agents, in .heron/agents/INDEX.md
heron serve                      # the live docs at http://127.0.0.1:7340/docs/, the agent
                                 # export at /agents/; Ctrl-C stops it
cd ../..
```

Or let one script do all of that on a scratch copy, so the example stays
as it is:

```sh
scripts/play.sh                  # petstore; or: scripts/play.sh parcels, make play EXAMPLE=parcels
```

## Edit in VS Code

[`editors/vscode`](editors/vscode) is the Heron extension for VS Code and the
editors built on it (Cursor, VSCodium): it starts `heron lsp` for diagnostics,
completion, hover, navigation, rename, formatting and fixes, colours Heron with
the TextMate grammars from `grammar/textmate`, shows a live preview of the node
under the cursor as its docs page shows it (**Heron: Open Preview to the Side**),
and runs Check, Lint and Generate as tasks. Build and install it:

```sh
cd editors/vscode && npm ci && npm run package   # writes heron.vsix
code --install-extension heron.vsix              # or Extensions: Install from VSIX…
```

CI uploads the same `heron.vsix` as the `heron-vsix` artifact of the `vscode`
lane; it isn't published to a marketplace. `heron` must be on `PATH`, or
`heron.path` set to it. [Its README](editors/vscode/README.md) lists the
settings and features.

Run the tests:

```sh
go test ./...                    # the Go tests (set up the spec first: scripts/spec-setup.sh)
scripts/ci.sh                    # the whole check, as CI runs it (or: make test)
```

The spec of Heron itself makes a bigger playground: `heron generate --entry
.heron/packages/github.com/aiviarium/heron-specs/heron docs agents`, after
`scripts/spec-setup.sh`, writes its site and its agent export. As advanced
use, `HERON_SPECS_DIR` points the build at a checkout of the spec you're
changing, as [Getting the spec](#getting-the-spec) says.

## Two repositories

| Repository | Holds | Versioned by |
| --- | --- | --- |
| `aiviarium/heron-specs` | The spec: the sealed package `heron/` (the language, the product, the command line, the tools' behaviour), authored in Heron. It never refers to code. | its package version and its `vX.Y.Z` tags |
| `aiviarium/heron` (this one) | The code: the `heron` binary, the standard packages, the docs theme and the VS Code extension. | its product version, which starts with the spec version |

This repository imports the spec as a package and never writes spec
content: the package is sealed, so nothing here can amend, scope or set
into its nodes, and a change to what the system does is made in
heron-specs first. The fixtures the parser, formatter and checker are
tested against are the spec's `example` nodes.

### Build only what the spec states

A change starts from behaviour the spec states, at the version heron.lock
pins. An implementer builds what the spec states and decides no design:
syntax, the surface of a standard package, a behaviour or the scope. When
building needs a behaviour the spec doesn't state, that's a finding for the
spec's authors, as the spec's guide says, and the change waits for a spec
version that states it.

After every change the tree stays green: `heron check`, `heron lint` and
`heron fmt --check` pass on the repository's tree, and `scripts/ci.sh`
passes.

## Getting the spec

The root `index.heron` imports the package by its git address,

```heron
import = ["std/impl@1", "git+https://github.com/aiviarium/heron-specs//heron@v0"]
```

and `heron.lock` pins it at a commit. No version of the spec is released
yet, so the pin names the branch `main` and the exact commit and checksum;
setup installs that commit. Before anything checks, install it:

```sh
scripts/spec-setup.sh            # heron run setup: installs the pinned spec
                                 # under .heron/packages/, from git
scripts/spec-setup.sh --update   # once versions are tagged, moves the pin to the newest v0 tag
```

To work against an unreleased spec, point `HERON_SPECS_DIR` at a checkout
of the package, normally the sibling `../heron-specs/heron`:

```sh
export HERON_SPECS_DIR=../heron-specs/heron
scripts/spec-setup.sh            # links the checkout at .heron/packages/
```

With it set, the link stands in for the installed package for `heron
check` and the language server, and the Go tests and the scripts read
the package from `$HERON_SPECS_DIR` directly. Unset it and run
`scripts/spec-setup.sh` again to go back to the pinned version.

## Versions

The product version is the spec version: this build implements the Heron
spec 0.6.0, so Heron is 0.6.0. The implementation's own builds of one spec
version follow a `+`, as build metadata, so they never claim a different
spec: `0.6.0+build1`, `0.6.0+build2`, and so on, the counter starting again
when the spec version changes.

## Checking it

```sh
scripts/ci.sh                                   # the whole check, run before every push
HERON_SPECS_DIR=../heron-specs/heron scripts/ci.sh
scripts/ci.sh --list                            # its lanes; scripts/ci.sh docs e2e runs those alone
scripts/play.sh                                 # heron serve on a copy of examples/petstore, and how to open it in VS Code
scripts/spec-docs.sh                            # the spec package as its docs site
scripts/pages.sh /tmp/site                      # the published site: the spec at /, agents/
```

`scripts/ci.sh` is the check, and it passes from a fresh clone. GitHub
Actions runs the same script on every push and pull request to `main`
(`.github/workflows/ci.yml`), with heron-specs checked out at the commit
`heron.lock` pins and linked in through `HERON_SPECS_DIR`; a manual run with
`spec = install` takes the lock-based `heron run setup` path instead. The
script sets up the spec package first, then runs gofmt, vet, the
generated-code checks, the Go, web, tree-sitter and VS Code extension tests, the fixtures, the
checks and lints of the repository's tree and the examples, and the
end-to-end scripts. It runs them as lanes, all at once, each one's output in
a log shown if it fails, and ends with a table of where the time went;
`--serial` runs them one after another. On GitHub each lane is a job of its
own, and the `ci` job passes when every lane did. `docs/PLAN.md` describes how the build was carried out
and `docs/STATUS.md` where it stands.

## The published site

`.github/workflows/pages.yml` publishes, on every push to `main`, the spec
package's own site with every lens its docs block builds, the user lens at
[aiviarium.github.io/heron](https://aiviarium.github.io/heron/) and the others under
[`/contributor/`](https://aiviarium.github.io/heron/contributor/) and
[`/explore/`](https://aiviarium.github.io/heron/explore/), with its agent export under
[`/agents/`](https://aiviarium.github.io/heron/agents/INDEX.md). `scripts/pages.sh <dir>`
builds the same site locally. The repository's **Settings > Pages > Source**
must be set to **GitHub Actions** for the deployment to run.

## License

Dual-licensed under MIT (`LICENSE-MIT`) or Apache-2.0 (`LICENSE-APACHE`), at your option.
