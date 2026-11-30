package docs

import (
	"os"
	"path/filepath"
	"testing"
)

// A format gets a page in the reference with its encoding, roots,
// statements and CDDL, and a call whose result a format writes links it.
func TestFormatPage(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.heron"), []byte(`import("std/types@2", "std/apis@2", "std/cbor@1")

notes: service {
  export_all(): call(notes_archive.Archive)
}

/// The file export_all sends.
notes_archive: format(cbor.codec, Archive) {
  | A CBOR file whose first element names it.

  cbor.deterministic()

  @cbor.array
  Archive: type {
    magic: Literal("acme-notes")
    notes: List(Note)
  }
}

Note: type {
  id: String
  updated_at: Timestamp
}
`), 0o644)
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	h := f["notes_archive.html"]
	mustHave(t, "format", h, `A CBOR file whose first element names it.`, `<code>cbor.codec</code>`, `<code>cbor.deterministic()</code>`, `CDDL`, `Archive = [&#34;acme-notes&#34;, notes: [* Note]]`, `updated_at: #6.1(int)`)
	mustHave(t, "call", f["notes.export_all.html"], `Formats`, `notes_archive`)
}
