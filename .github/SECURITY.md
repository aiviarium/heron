# Security

## What heron runs

`heron` reads trees that other people may have written. What it does with them depends on
the command.

- **Checking, linting, formatting and generating.** `heron check`, `lint`, `fmt` and
  `generate` don't start processes from the tree and write only the files the command writes:
  formatted sources, and generated files under `.heron/` and where a target says. Macros and
  other code that runs while a tree is read can't start a process or write a file.
- **Tasks.** `heron run <task>` runs the tree's code, which can start processes and write
  files with your permissions, as a Makefile or a package script does. Run tasks only from
  trees you trust. A task marked `<confirm>` asks before it runs.
- **Packages from Git.** `heron run setup` fetches the packages a tree imports from Git.
  `heron.lock` pins each at a commit with a checksum, and an install whose checksum doesn't
  match is refused.
- **`heron serve` and the language server.** `heron serve` listens on the loopback address
  unless `--addr` names another, and authenticates nobody: whoever reaches the address can
  read the workspace. It refuses API requests from pages of another origin. `heron lsp`
  talks to its editor over standard input and output.
- **Installing.** `scripts/install.sh` checks the archive it downloads against the release's
  `SHA256SUMS` before it installs it.

## Supported versions

Fixes go into the latest release. Heron is at 0.x, and older releases aren't maintained.

## Reporting a vulnerability

Please don't open a public issue. Use **Report a vulnerability** under the repository's
Security tab, which opens a private report to the maintainers.

Say what you found, how to reproduce it and what an attacker gains. You'll get an answer
within a week. Once a fix is released, the report is published with credit to you, unless
you'd rather not be named.

These are vulnerabilities:

- `check`, `lint`, `fmt` or `generate` starting a process from a tree, or writing a file
  beyond what the command and its targets write.
- A package installed although its checksum doesn't match `heron.lock`.
- A `heron serve` API request from another origin that succeeds.

A task doing what its code says is not a vulnerability, nor is `heron serve` showing the
workspace to someone who can reach an address you gave it with `--addr`.
