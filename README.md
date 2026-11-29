<h1><a href="https://github.com/aiviarium/heron"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/aiviarium/.github/main/brand/lockups/lockup-heron.svg"><img src="https://raw.githubusercontent.com/aiviarium/.github/main/brand/lockups/lockup-heron-light.svg" alt="Heron" height="56"></picture></a><br><a href="https://github.com/aiviarium/heron/actions/workflows/ci.yml"><img src="https://aiviarium-badges.helight.workers.dev/heron/github/actions/workflow/status/aiviarium/heron/ci.yml?branch=main&label=CI" alt="CI"></a> <a href="https://github.com/aiviarium/heron/releases"><img src="https://aiviarium-badges.helight.workers.dev/heron/github/v/release/aiviarium/heron?include_prereleases" alt="Release"></a> <a href="#license"><img src="https://aiviarium-badges.helight.workers.dev/heron/github/license/aiviarium/heron" alt="License"></a></h1>

A language for writing down what a system does, and the tool that checks it, runs its tasks
and builds its docs.

A Heron tree is plain text that a team reviews like code: rules, scenarios, APIs, data and
prose, in files that refer to each other. `heron` checks that the references hold and the
data has its types. It formats the files and lints the prose, and `heron run` runs the
tree's tasks. It also writes a documentation site with a page for each part of the tree, and an export of the
tree in Markdown for coding agents. The language server and the VS Code extension show the
same diagnostics while you edit.

This repository holds the `heron` binary, its standard packages, the docs theme and the VS
Code extension. What Heron does is specified apart from it, in Heron, in
[aiviarium/specs](https://github.com/aiviarium/specs).

Heron is at 0.x. A release can still change the language and the standard packages in ways
that make a tree that checked before fail, so pin the release a project uses.

## Install

On Linux or macOS:

```bash
curl -fsSL https://raw.githubusercontent.com/aiviarium/heron/main/scripts/install.sh | sh
```

The script installs the latest release to `~/.local/bin` after checking its SHA-256.
`HERON_VERSION=0.6.0+build1` picks a release, which is what a project's CI should do. On
Windows, take `heron-windows-amd64.zip` from the
[releases](https://github.com/aiviarium/heron/releases) and put `heron.exe` on your `PATH`.
Each release also has `heron.vsix`, the VS Code extension.

The standard packages are built in. A tree that imports packages from Git also needs `git`.
To build `heron` yourself, see [CONTRIBUTING.md](.github/CONTRIBUTING.md#building-heron).

## Quick start

In an empty folder, write `index.heron`:

```heron
import = ["std/doc@1"]

shopper: actor {{ Someone who buys from the shop. }}

checkout: section {
  | How a shopper pays for an order.

  total: term {{ The sum of an order's lines, with tax, in the order's currency. }}

  total_shown: rule(shopper) {
    must {{ see the order's [total](#checkout.total) before paying }}
  }
}
```

Then, in the folder:

```bash
heron check          # no output and exit 0: the tree checks
heron lint           # the lints and the prose checks
heron serve          # the docs at http://127.0.0.1:7340/docs/, following your edits
heron generate docs  # the same site as files, in .heron/docs/
```

[`examples/`](examples) has larger trees, such as `parcels`, one API served over HTTP, gRPC, Connect and Sparrow.

## Documentation

The documentation is at [aiviarium.helight.dev/heron](https://aiviarium.helight.dev/heron/), the
site Heron builds from its own spec. The version switch at the top opens the docs of a
release.

- [Getting started](https://aiviarium.helight.dev/heron/heron_docs.learn.getting_started.html)
  installs `heron` and builds a first tree and its site.
- [How-to guides](https://aiviarium.helight.dev/heron/heron_docs.learn.howtos.html) take one task
  each, from installing to giving agents the spec.
- [Language](https://aiviarium.helight.dev/heron/heron.language.html) is the reference for the
  format, schemas, markup, data, APIs, specifications and scripting.
- [Commands](https://aiviarium.helight.dev/heron/heron.cli.html) has every `heron` command and
  its options.
- [For contributors](https://aiviarium.helight.dev/heron/contributor/), the same spec shows
  the pages for people who work on Heron.
- The [agent export](https://aiviarium.helight.dev/heron/agents/INDEX.md) is the spec as
  Markdown for coding agents, with [llms.txt](https://aiviarium.helight.dev/heron/llms.txt).

## Contributing and security

[CONTRIBUTING.md](.github/CONTRIBUTING.md) says how Heron is built from its spec and how
changes get in. A change to what Heron does starts in aiviarium/specs, and a pull request starts
with an issue. [SECURITY.md](.github/SECURITY.md) says what `heron` runs and how to report a
vulnerability.

## License

Licensed under either of the [Apache License, Version 2.0](LICENSE-APACHE) or the
[MIT license](LICENSE-MIT), at your option. Contributions are licensed the same way.

The icons under [`std/site/icons`](std/site/icons) are from [Lucide](https://lucide.dev), under its ISC license.
