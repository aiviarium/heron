package check

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/resolve"
)

func checkSrc(t *testing.T, files map[string]string) *Result {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	return NewSession().Check(id)
}

// The spec's resource_ops example: what the macro produces joins the api
// body, so a reference to a produced op resolves.
func TestMacroExpansion(t *testing.T) {
	r := checkSrc(t, map[string]string{"index.heron": `import = ["std/types@1", "std/http@1", "std/doc@1"]

// Adds a list and a get op for a resource, wherever an api body invokes it.
resource_ops(name: String, path: String): macro = (heron)"""
  @http<get>("$path")
  list_${name}s(@query cursor?: String): op(List(${name.pascal}))

  @http<get>("$path/:id")
  get_$name(@path id: Int): op(${name.pascal})
"""

Category: type {
  id: Int
}

store: api {
  resource_ops(name = "category", path = "/categories")
}

notes: section {{ [store.get_category] and [store.list_categorys] are produced. }}
`})
	if len(r.Diags) != 0 {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
	store := r.Tree.Find("store")
	var names []string
	for _, c := range store.Children {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, " "); got != "list_categorys get_category" {
		t.Fatalf("store holds %q", got)
	}
}

// A macro exported by a sealed package expands into the importer's body:
// the nodes are the importer's, at the invocation's place, with references
// bound from the arguments, and an error in what it produced is reported at
// the invocation with the line it came from.
func TestMacroFromSealedPackage(t *testing.T) {
	pkg := `import = ["std/schema@1", "std/types@1", "std/doc@1"]

guides: package(version = "1.0", sealed = true) {
  rules(author: Ref(actor)): macro = (heron)"""
    one_behaviour: rule($author) {
      while {{ a rule states two behaviours }}
      should {{ split it }}
      rationale {{ Each is checked alone. }}
    }

    | Text the guide adds.
    """

  broken(author: Ref(actor)): macro = (heron)"""
    ok: rule($author) {
      must {{ do one thing }}
    }
    bad: rule($author) {
      must {{ see [missing] }}
    }
    """
}
`
	r := checkSrc(t, map[string]string{
		"guides/index.heron": pkg,
		"index.heron": `import = ["std/schema@1", "std/types@1", "std/doc@1", "./guides/"]

writer: actor {{ Writes the spec. }}

guide: section {
  | Before.
  guides.rules(author = writer)
  | After.
}

see: section {{ As [guide.one_behaviour] says. }}
`})
	if len(r.Diags) != 0 {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
	g := r.Tree.Find("guide")
	if len(g.Children) != 1 || g.Children[0].Name != "one_behaviour" {
		t.Fatalf("guide holds %v", g.Children)
	}
	var text []string
	for _, p := range g.Prose {
		text = append(text, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p.N.Text()), "|")))
	}
	if got := strings.Join(text, " / "); got != "Before. / Text the guide adds. / After." {
		t.Errorf("prose in order %q", got)
	}

	r = checkSrc(t, map[string]string{
		"guides/index.heron": pkg,
		"index.heron": `import = ["std/schema@1", "std/types@1", "std/doc@1", "./guides/"]

writer: actor {{ Writes the spec. }}

guide: section {
  guides.broken(author = writer)
}
`})
	if len(r.Diags) != 1 {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
	d := r.Diags[0]
	if !strings.HasSuffix(d.File, "index.heron") || strings.Contains(d.File, "guides") || !strings.Contains(d.Message, "line 5 of what broken produced") {
		t.Fatalf("diagnostic %+v", d)
	}
}

// A macro's arguments are checked against its parameters, and a macro that
// fails to expand is reported at the invocation.
func TestMacroInvocationErrors(t *testing.T) {
	r := checkSrc(t, map[string]string{"index.heron": `import = ["std/types@1", "std/doc@1"]

fields(name: String): macro = (heron)"""
  ${name}_count: Int
"""

counts: type {
  fields(name = 3)
}
`})
	if !r.Diags.HasErrors() {
		t.Fatal("a wrong argument type passed")
	}
	if !strings.Contains(fmt.Sprint(r.Diags), "expected String, got a number") {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
}

// A reference passed to a macro is written into what it produces as a path
// that resolves to the same node from the invocation: an actor of another
// package qualified by its package, through the folder it's imported by or
// its package node, even where the invoking tree has an actor of the same
// name.
func TestMacroRefFromAnotherPackage(t *testing.T) {
	guides := `import = ["std/schema@1", "std/types@1", "std/doc@1"]

guides: package(version = "1.0", sealed = true) {
  rules(author: Ref(actor)): macro = (heron)"""
    one_behaviour: rule($author) {
      must {{ split a rule that states two behaviours }}
    }
    """
}
`
	for _, c := range []struct{ name, people, arg, want string }{
		{"root", `import = ["std/schema@1", "std/types@1", "std/doc@1"]

editor: actor {{ Edits the guide. }}
`, "people.editor", "rule(people.editor)"},
		{"package node", `import = ["std/schema@1", "std/types@1", "std/doc@1"]

people: package(version = "1.0", sealed = true) {
  team: section {
    editor: actor {{ Edits the guide. }}
  }
}
`, "people.team.editor", "rule(people.team.editor)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := checkSrc(t, map[string]string{
				"guides/index.heron": guides,
				"people/index.heron": c.people,
				"index.heron": `import = ["std/schema@1", "std/types@1", "std/doc@1", "./guides/", "./people/"]

editor: actor {{ Writes the spec. }}

guide: section {
  guides.rules(author = ` + c.arg + `)
}
`})
			if len(r.Diags) != 0 {
				t.Fatalf("diagnostics: %v", r.Diags)
			}
			if len(r.Tree.Expansions) != 1 || !strings.Contains(r.Tree.Expansions[0].Src, c.want) {
				t.Fatalf("produced %v, want %s", r.Tree.Expansions, c.want)
			}
			rule := r.Tree.Find("guide.one_behaviour")
			if rule == nil {
				t.Fatal("no guide.one_behaviour")
			}
			// The rule's actor is the package's, not the tree's own editor.
			r.Complete()
			own := r.Tree.Find("editor")
			theirs := 0
			for _, n := range r.Checker.Refs {
				if n == own {
					t.Fatal("the produced rule names the tree's own editor")
				}
				if n.Name == "editor" {
					theirs++
				}
			}
			if theirs == 0 {
				t.Fatal("nothing names the package's editor")
			}
		})
	}
}

// A macro whose source is a template file produces what the same template
// written inline produces, filled from the arguments the same way, and a
// file two macros name is read once for both.
func TestMacroSourceFile(t *testing.T) {
	tmpl := `@http<get>("$path")
list_${name}s(@query cursor?: String): op(List(${name.pascal}))

@http<get>("$path/:id")
get_$name(@path id: Int): op(${name.pascal})
`
	inline := strings.ReplaceAll(strings.TrimSuffix(tmpl, "\n"), "\n", "\n  ")
	body := `
Category: type {
  id: Int
}

store: api {
  resource_ops(name = "category", path = "/categories")
}

notes: section {{ [store.get_category] and [store.list_categorys] are produced. }}
`
	head := `import = ["std/types@1", "std/http@1", "std/doc@1"]

`
	want := checkSrc(t, map[string]string{"index.heron": head + "resource_ops(name: String, path: String): macro = (heron)\"\"\"\n  " + inline + "\n\"\"\"\n" + body})
	if len(want.Diags) != 0 || len(want.Tree.Expansions) != 1 {
		t.Fatalf("inline: %v", want.Diags)
	}
	r := checkSrc(t, map[string]string{
		"index.heron": head + `include = ["./api/*.heron"]

resource_ops(name: String, path: String): macro(source = "./api/resource_ops.macro.heron")
` + body,
		// A pattern in include skips template files.
		"api/resource_ops.macro.heron": tmpl,
		"api/more.heron":               "other_ops(name: String, path: String): macro(source = \"./resource_ops.macro.heron\")\n",
	})
	if len(r.Diags) != 0 {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
	if len(r.Tree.Expansions) != 1 || r.Tree.Expansions[0].Src != want.Tree.Expansions[0].Src {
		t.Fatalf("produced %q, want %q", r.Tree.Expansions[0].Src, want.Tree.Expansions[0].Src)
	}
	if len(r.Tree.Templates) != 1 || len(r.Tree.Files) != 2 {
		t.Fatalf("templates %d, files %d", len(r.Tree.Templates), len(r.Tree.Files))
	}
	for _, f := range r.Tree.Files {
		if strings.HasSuffix(string(f.ID), ".macro.heron") {
			t.Fatal("a template file is one of the tree's files")
		}
	}
}

// What a macro's source may be, and how many of its forms it has, are
// errors at the declaration; a template file is never included, nor a
// tree's entry point.
func TestMacroSourceErrors(t *testing.T) {
	const head = "import = [\"std/types@1\", \"std/doc@1\"]\n\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"source and template", map[string]string{"index.heron": head + "m(x: String): macro(source = \"./m.macro.heron\") = (heron)\"\"\"\n  $x: section {}\n\"\"\"\n", "m.macro.heron": "$x: section {}\n"},
			"macro m takes exactly one of a source, a template and a do body"},
		{"source and do", map[string]string{"index.heron": head + "m(x: String): macro(source = \"./m.macro.heron\") do {\n  emit(source = x)\n}\n", "m.macro.heron": "$x: section {}\n"},
			"macro m takes exactly one of a source, a template and a do body"},
		{"none", map[string]string{"index.heron": head + "m(x: String): macro\n"},
			"macro m takes exactly one of a source, a template and a do body"},
		{"missing file", map[string]string{"index.heron": head + "m(x: String): macro(source = \"./gone.macro.heron\")\n"},
			"cannot read ./gone.macro.heron, the source of macro m: no such file"},
		{"not a template file", map[string]string{"index.heron": head + "m(x: String): macro(source = \"./m.heron\")\n", "m.heron": "a: section {}\n"},
			"the source of macro m is a template file, whose name ends in .macro.heron"},
		{"not plain", map[string]string{"index.heron": head + "let n = \"m\"\nm(x: String): macro(source = \"./$n.macro.heron\")\n"},
			"the source of macro m is a plain string"},
		{"included", map[string]string{"index.heron": head + "include = [\"./m.macro.heron\"]\n", "m.macro.heron": "a: section {}\n"},
			"./m.macro.heron is a template file: only a macro's source names it, and it's never included"},
		{"an insert that doesn't parse", map[string]string{"index.heron": head + "m(x: String): macro(source = \"./m.macro.heron\")\n", "m.macro.heron": "${x: section {}\n"},
			"m.macro.heron"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := checkSrc(t, c.files)
			if !strings.Contains(fmt.Sprint(r.Diags), c.want) {
				t.Fatalf("diagnostics: %v, want %q", r.Diags, c.want)
			}
		})
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "m.macro.heron")
	os.WriteFile(p, []byte("a: section {}\n"), 0o644)
	id, _ := resolve.Canonical(p)
	if r := NewSession().Check(id); !strings.Contains(fmt.Sprint(r.Diags), "m.macro.heron is a template file: only a macro's source names it, and it's never a tree's entry point") {
		t.Fatalf("a template file as the entry point: %v", r.Diags)
	}
}
