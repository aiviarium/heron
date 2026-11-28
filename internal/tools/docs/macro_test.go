package docs

import (
	"path/filepath"
	"strings"
	"testing"
)

// A macro renders nothing of its own in any of its forms, an `=` template,
// a `do` body or a template file: what it produces renders where it's
// invoked.
func TestMacrosRenderWhereInvoked(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.heron": `import = ["std/doc@1"]

/// From a template.
inline_notes(text: String): macro = (heron)"""
  | $text
"""

/// From a do body.
do_notes(text: String): macro do {
  emit(source = "| " + text)
}

/// From a template file.
file_notes(text: String): macro(source = "./notes.macro.heron")

guide: section {
  inline_notes(text = "Inline words.")
  do_notes(text = "Emitted words.")
  file_notes(text = "Filed words.")
}
`,
		"notes.macro.heron": "| $text\n",
	})
	_, files := lensFiles(t, filepath.Join(dir, "index.heron"))
	all := ""
	for p, f := range files {
		if strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".md") {
			all += f
		}
	}
	for _, w := range []string{"From a template", "From a do body", "From a template file", "notes.macro.heron"} {
		if strings.Contains(all, w) {
			t.Errorf("a macro renders as a node: %q", w)
		}
	}
	mustHave(t, "guide.html", files["guide.html"], "Inline words.", "Emitted words.", "Filed words.")
}
