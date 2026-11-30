package lsp_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/tools/lsp/lsptest"
)

const fragKit = `import("std/schema@1", "std/types@2", "std/doc@1")

kit: package(version = "1.0") {
  /// The ops every service shares.
  probes: fragment(on = [types.service]) {
    /// Answers while the process runs.
    health(): call
  }

  /// Text for a section.
  aside(who: Ref(actor)): fragment(on = [section]) {
    | Written for [who].
  }
}
`

const fragIndex = `import("std/types@2", "std/doc@1", "./kit/")

writer: actor {{ Writes. }}

notes: service {
  kit.probes()
}

guide: section {
  kit.aside(who = writer)
}

page: section {{ See [notes.health]. }}
`

// Hover, definition and completion see a fragment as it's declared, and a
// member an invocation added as the fragment's.
func TestFragments(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "kit", "index.heron"), fragKit)
	write(t, filepath.Join(dir, "index.heron"), fragIndex)
	c := start(t, dir)
	kitURI := lsptest.FileURI(filepath.Join(dir, "kit", "index.heron"))
	indexURI := lsptest.FileURI(filepath.Join(dir, "index.heron"))
	c.Open(indexURI, fragIndex)
	noDiagnostics(t, c, "index")
	c.Open(kitURI, fragKit)
	noDiagnostics(t, c, "kit")

	var h struct {
		Contents struct{ Value string }
	}
	// A parameter in the fragment's body.
	if err := c.Call("textDocument/hover", pos(kitURI, lsptest.At(fragKit, "[who]", 0, 2)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "who") {
		t.Errorf("hover on a fragment's parameter: %q", h.Contents.Value)
	}

	// A member an invocation added goes to the fragment's line.
	var locs []location
	if err := c.Call("textDocument/definition", pos(indexURI, lsptest.At(fragIndex, "notes.health", 0, 8)), &locs); err != nil {
		t.Fatal(err)
	}
	want := lsptest.At(fragKit, "health(): call", 0, 0)
	if len(locs) != 1 || locs[0].URI != kitURI || locs[0].Range.Start.Line != want.Line {
		t.Errorf("definition of an invoked member: %+v", locs)
	}
	if err := c.Call("textDocument/hover", pos(indexURI, lsptest.At(fragIndex, "notes.health", 0, 8)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "probes") {
		t.Errorf("hover on an invoked member doesn't name the fragment: %q", h.Contents.Value)
	}

	// At the start of a member, only the fragments that land there.
	src := strings.Replace(fragIndex, "  kit.probes()\n", "  kit.\n", 1)
	c.Replace(indexURI, src)
	l := complete(t, c, indexURI, lsptest.At(src, "  kit.\n", 0, 6), ".")
	if !l.has("probes") || l.has("aside") {
		t.Errorf("completion in a service body: %v", l.labels())
	}
}
