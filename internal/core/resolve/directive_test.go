package resolve

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/diag"
)

// Directive calls add up in order, at a file's root and in a scoped body,
// and leave no node behind.
func TestDirectiveCalls(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.heron": `import("std/doc@1")
import("std/types@1")
include("./a.heron")
include("./b.heron")

refunds.{
  include("./r.heron")
}
`,
		"a.heron": "a = 1\n",
		"b.heron": "b = 2\n",
		"r.heron": "window = 30\n",
	})
	tr := resolveDir(t, dir, "index.heron")
	wantNoDiags(t, tr)
	var names []string
	for _, c := range tr.Root.Children {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, " "); got != "a b refunds" {
		t.Errorf("root children %q, want the included files' nodes in order and refunds, no directive node", got)
	}
	if tr.Find("refunds.window") == nil {
		t.Error("refunds.window: the scoped include mounts nothing")
	}
	if tr.Find("import") != nil || tr.Find("include") != nil {
		t.Error("a directive's node stays in the tree")
	}
	if len(tr.Imports) < 2 {
		t.Errorf("imports %d, want both calls' packages", len(tr.Imports))
	}
}

// A package's body takes directives; any other body reports one.
func TestDirectiveOutsideAFileBody(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.heron": `shop: package(version = "1.0") {
  include("./a.heron")
}

x: section {
  import("std/doc@1")
}
`,
		"a.heron": "a = 1\n",
	})
	tr := resolveDir(t, dir, "index.heron")
	if tr.Find("shop.a") == nil {
		t.Error("shop.a: the package body's include mounts nothing")
	}
	wantDiag(t, tr, "directive: import stands only in a file body")
}

// Each argument is a plain string literal, `as` takes one entry, and an
// include has no `as`.
func TestDirectiveArguments(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.heron": `let v = "1"
import("std/doc@${v}")
import(true)
import("std/doc@1", "std/types@1", as = both)
include("./a.heron", as = a)
`,
		"a.heron": "a = 1\n",
	})
	tr := resolveDir(t, dir, "index.heron")
	wantDiag(t, tr, "type: import entries are plain strings, without interpolation")
	wantDiag(t, tr, "type: expected String, got true")
	wantDiag(t, tr, "directive: an import with as takes exactly one entry")
	wantDiag(t, tr, "unknown-argument: include takes no argument as")
}

// `as` makes an import visible under that name alone.
func TestImportAs(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.heron": `import("./people/", as = staff)

intro = staff.ann
`,
		"people/index.heron": "ann = 1\n",
	})
	tr := resolveDir(t, dir, "index.heron")
	wantNoDiags(t, tr)
	sc := tr.FileScope(tr.Entry.ID)
	if b := sc.Lookup("staff", nil, -1); b.Node == nil || b.Node.Child("ann") == nil {
		t.Error("staff doesn't name the imported file's root")
	}
	if b := sc.Lookup("people", nil, -1); b.Found() {
		t.Error("an import with as is visible under its folder's name too")
	}
	if b := sc.Lookup("ann", nil, -1); b.Found() {
		t.Error("an import with as makes its names visible directly too")
	}
}

// The old form still works, with a deprecation warning whose fix writes
// the call.
func TestDeprecatedDirectives(t *testing.T) {
	src := "import = [\"std/doc@1\"]\n\ninclude = [\n  \"./a.heron\", // a\n]\n"
	dir := writeTree(t, map[string]string{"index.heron": src, "a.heron": "a = 1\n"})
	tr := resolveDir(t, dir, "index.heron")
	if tr.Find("a") == nil {
		t.Error("the old include mounts nothing")
	}
	n := 0
	var edits []diag.Edit
	for _, d := range tr.Diags {
		if d.Code != "deprecated-directive" {
			t.Errorf("unexpected %s: %s", d.Code, d.Message)
			continue
		}
		n++
		if len(d.Fixes) != 1 || d.Fixes[0].Suggestion {
			t.Fatalf("%s: want one fix that isn't a suggestion", d.Message)
		}
		edits = append(edits, d.Fixes[0].Edits...)
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].Start > edits[j].Start })
	for _, e := range edits {
		src = src[:e.Start] + e.New + src[e.End:]
	}
	if n != 2 {
		t.Fatalf("%d deprecation warnings, want 2", n)
	}
	want := "import(\"std/doc@1\")\n\ninclude(\n  \"./a.heron\", // a\n)\n"
	if src != want {
		t.Errorf("fixed:\n%s\nwant:\n%s", src, want)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	wantNoDiags(t, resolveDir(t, dir, "index.heron"))
}
