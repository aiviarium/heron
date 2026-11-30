# Sparrow test vectors, pinned

`schema.json`, `admin.json` and `status.json` are copied unchanged from the
`test-vectors/` folder of the Sparrow repository at the commit that
`../sparrow.pin` names (repository URL, then commit):

    https://github.com/aiviarium/sparrow 6b3e74758a4c8d053de7e412280f11f03d915f64

The tests of `internal/core/rpc/sparrowschema` read `../sparrow.pin` and
check heron's canonical encoding, facet, interface and schema hashes,
conformance, deltas and the core status codes against these files. CI runs
`scripts/sparrow-vectors.sh --check`, which fetches the repository at the
pin and fails when a file here differs from it.

Don't edit these files. Moving the pin is a deliberate change in a commit of
its own: run `scripts/sparrow-vectors.sh --update <commit>`, which rewrites
`../sparrow.pin` and moves this folder to `sparrow-<short commit>`, then make
the tests pass and commit that alone.
