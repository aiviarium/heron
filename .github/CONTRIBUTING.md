# Contributing to Heron

This page says how Heron is built from its spec, how to build and check it, and how a change
gets from an idea to `main`.

## Two repositories

| Repository | Holds | Versioned by |
| --- | --- | --- |
| [aiviarium/specs](https://github.com/aiviarium/specs) | The sealed package `heron/spec/`, written in Heron, which specifies the language and the command line and how each tool behaves. It never refers to code. Beside it, `heron/docs/`, the site's getting started, how-tos, concepts and theme, which imports the spec. | its package version and its `heron/spec/vX.Y.Z` and `heron/docs/vX.Y.Z` tags |
| aiviarium/heron (this one) | The `heron` binary and its standard packages, with the docs theme and the VS Code extension. | its product version, which starts with the spec version |

This repository imports the spec as a package and never writes spec content. The package is
sealed, so nothing here can amend, scope or set into its nodes. The parser, formatter and
checker are tested against the spec's `example` nodes.

## Building from the spec

A change starts from behaviour the spec states, on aiviarium/specs `main` or the branch the change is paired with. Whoever
builds it decides no design, such as syntax, a standard package's kinds and funcs, a
behaviour or the scope. When building needs a behaviour the spec doesn't state, that's a
finding for the spec's authors, as the spec's guide says. The change waits for a spec
version that states it, so **a change to what Heron does is made in aiviarium/specs first**.

Plans don't go in this repository. What a plan decides goes into the spec, and open work
into an issue. `scripts/ci.sh` fails on files such as `PLAN.md` or `STATUS.md`.

After every change, `heron check`, `heron lint` and `heron fmt --check` pass on the
repository's tree, and so does `scripts/ci.sh`.

## Before you write code

**Open an issue first** for a feature, a change in behaviour or anything larger than an
obvious fix. Say what you want to do and why, at a scope that one review can cover. A
feature pull request with no issue behind it will be closed. Typo fixes, broken links and
small documentation corrections can go straight to a pull request.

| Form | For |
| --- | --- |
| Feature | Something Heron can't do at all yet |
| Improvement | Something Heron does already, but could do more easily, faster or more clearly |

### Using language models

Using a model to help is fine. Read every line of a change before you submit it, and be
able to explain it. Issues and pull requests that an agent opened with nobody reading them
will be closed. The prose in the repository passes Vale, whose rules catch the usual machine
phrasing.

## Building heron

You need Git and Go 1.24.7 or newer. The checks and the VS Code extension also need Node.js
22, with corepack running pnpm at the version that `web/package.json` names (10.28.0).

```bash
git clone https://github.com/aiviarium/heron.git
cd heron
scripts/build.sh            # checks the prerequisites and writes bin/heron (or: make build)
bin/heron version           # heron 0.6.0+build1, the spec version, commit, build time
make install                # copies bin/heron to ~/.local/bin (PREFIX=… to change)
```

`go install ./cmd/heron` builds the same binary without `scripts/build.sh`, but then `heron
version` reports the commit and build time Go recorded, or `unknown`. From outside a
checkout, `go install github.com/aiviarium/heron/cmd/heron@main` builds the tip of `main`.
Go ignores the release tags, whose `+build` part is build metadata to it.

`std/sparrow` binds APIs to [Sparrow](https://github.com/aiviarium/sparrow). Go takes
Sparrow's module from the Go proxy, at the commit `go.mod` pins.

To try it on an example without changing the example:

```bash
scripts/play.sh             # heron serve on a scratch copy of examples/petstore
scripts/play.sh parcels     # or another example (make play EXAMPLE=parcels)
```

### The VS Code extension

[`editors/vscode`](../editors/vscode) is the extension for VS Code and the editors built on
it, such as Cursor and VSCodium. It starts `heron lsp` and colours Heron with the TextMate
grammars from `grammar/textmate`. It also shows a live preview of the node under the cursor,
and runs Check, Lint and Generate as tasks.

```bash
cd editors/vscode && npm ci && npm run package   # writes heron.vsix
code --install-extension heron.vsix
```

Each release has the same `heron.vsix` among its files. [The extension's
README](../editors/vscode/README.md) lists its settings.

## Getting the spec

The root `index.heron` imports the spec by its Git address,

```heron
import("std/impl@1", "git+https://github.com/aiviarium/specs//heron/spec@v0")
```

and `heron.lock` pins it at a commit. The pin moves at releases, to a tag; between them
it's left alone. CI doesn't read it: it checks a branch against the aiviarium/specs branch
of the same name, when there is one, and otherwise against `main`. A change that needs a
spec change pushes a branch of the same name to both repositories, and both pull requests
are merged together, heron first. Install the spec before anything checks:

```bash
scripts/spec-setup.sh            # heron run setup: installs the pinned spec under .heron/packages/
scripts/spec-setup.sh --update   # moves each pin to the newest v0 tag of its folder
```

To work against a spec you're changing, point `HERON_SPECS_DIR` at a checkout of the
package, normally the sibling `../specs/heron/spec`:

```bash
export HERON_SPECS_DIR=../specs/heron/spec
scripts/spec-setup.sh            # links the checkout at .heron/packages/
```

With it set, `heron check` and the language server read the linked checkout in place of the
installed package, and the Go tests and the scripts read the package from
`$HERON_SPECS_DIR`. Unset it and run `scripts/spec-setup.sh` again to go back to the pinned
version.

## Checking it

```bash
scripts/ci.sh                                   # the whole check, as CI runs it (or: make test)
HERON_SPECS_DIR=../specs/heron/spec scripts/ci.sh
scripts/ci.sh --list                            # its lanes; scripts/ci.sh docs e2e runs those alone
go test ./...                                   # the Go tests alone, after scripts/spec-setup.sh
scripts/spec-docs.sh                            # the spec package as its docs site
scripts/pages.sh /tmp/site                      # the published site, released builds under v/
```

`scripts/ci.sh` passes from a fresh clone. It sets up the spec package, then runs gofmt,
vet, the generated-code checks, the Go, web, tree-sitter and VS Code extension tests, the
fixtures, the checks and lints of the repository's tree and the examples, Vale on the
repository's Markdown and the end-to-end scripts. It runs them as lanes, all at once, and
shows a lane's log when it fails. With `--serial` it runs them one after another.

GitHub Actions runs the same script on every push and pull request to `main`
(`.github/workflows/ci.yml`), each lane as a job, with aiviarium/specs checked out at the
commit `heron.lock` pins. The `ci` job passes when every lane did, and `main` requires it.
A pull request's run finishes within 5 minutes of the push: a new lane, or one that grows,
keeps to that budget.

A pull request is ready when:

- `scripts/ci.sh` passes.
- Behaviour that changed has a test, and the spec states it.
- The docs that describe the change are updated in the same pull request.
- The pull request links its issue and stays within it.

## Versions and releases

Heron's version starts with the version of the spec it's built to. This build follows the
Heron spec 0.6.0, so Heron is 0.6.0. Each build of one spec version adds a counter after a
`+`, as build metadata, which keeps a build from claiming a different spec: `0.6.0+build1`,
`0.6.0+build2`, and so on. The counter starts again when the spec version changes.
[docs/RELEASING.md](../docs/RELEASING.md) says how a release is made.

## The published site

aiviarium/specs publishes the spec's site with the docs of its other projects, at
[aiviarium.helight.dev/heron](https://aiviarium.helight.dev/heron/). Its Pages workflow runs
this repository's `scripts/pages.sh` against the specs' `main`, on every push there, once a
day, and after a release when `SPECS_PAGES_TOKEN` is set. This repository's own Pages only
redirect the old address, aiviarium.github.io/heron, to the new one.
The pages for people who use Heron are at the root, the others under `contributor/` and
`explore/`, and the agent export under `agents/`. Each spec version that a release follows
has its own build under `v/<version>/`, for the version switch. `scripts/pages.sh <dir>`
builds the same site.

## Reporting bugs

Open an issue with what you ran, what you expected and what happened, and what `heron
version` prints. Take tokens and private addresses out before you paste anything. Don't
report security problems in an issue. [SECURITY.md](SECURITY.md) says where they go.

## License

Heron is licensed under either of the [Apache License, Version 2.0](../LICENSE-APACHE) or
the [MIT license](../LICENSE-MIT), at your option. By contributing you agree that your
contribution is licensed the same way, with no further terms.
