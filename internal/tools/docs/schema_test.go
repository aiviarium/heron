package docs

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// schemaTree is a package of interface elements with kinds, annotations,
// flags and categories of its own, and types with nested fields.
const schemaTree = "testdata/schema/index.heron"

// siteFiles renders a site and returns its files by path.
func siteFiles(t *testing.T, s *Site) map[string]string {
	t.Helper()
	files, err := s.Files()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		out[f.Path] = string(f.Content)
	}
	return out
}

// mainOf is a page's main column.
func mainOf(h string) string {
	i := strings.Index(h, `<main id="main"`)
	j := strings.Index(h, `</main>`)
	if i < 0 || j < i {
		return ""
	}
	return h[i:j]
}

// refLinkRe matches the sidebar's link to the Reference, marked current.
var refLinkRe = regexp.MustCompile(`<div class="nav-group nav-site"><ul class="nav"><li><a href="[^"]+" aria-current="true"><svg[^>]*>.*?</svg><span class="t">Reference</span></a></li>`)

// The Reference area gathers the API reference, the schema reference and
// the commands, each part under its heading where more than one has a
// page; the API pages keep their place and look; commands leave the Docs
// area, and the section that holds them links them.
func TestReferenceParts(t *testing.T) {
	t.Parallel()
	f := siteFiles(t, site(t, schemaTree))
	nav := regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(f["Server.html"])
	mustHave(t, "reference nav", nav, `<div class="nav-part">Schema</div>`, `<details class="nav-types nav-fold" data-key="fold:ui"`, `href="_schema.ui.panel.html"`, `href="_schema.ui.shortcut.html"`, `<div class="nav-part">API</div>`)
	if i, j := strings.Index(nav, `nav-part">API`), strings.Index(nav, `nav-part">Schema`); i < 0 || j < i {
		t.Error("the API part doesn't come before the Schema part")
	}
	if !refLinkRe.MatchString(nav) || !strings.Contains(nav, `<li><a href="_reference.html" aria-current="true">`) {
		t.Error("the sidebar's site group doesn't link the Reference's landing page as current")
	}
	// The Reference opens at a page of its own: its parts under their
	// headings, each group a tile linking its first page; every other page
	// of the Reference links it from its breadcrumb.
	landing := f["_reference.html"]
	if landing == "" {
		t.Fatal("the Reference has no landing page")
	}
	main := mainOf(landing)
	mustHave(t, "reference landing", main, `<h1 class="page-title">`, `Reference</h1>`, `id="part-api"`, `id="part-schema"`, `<div class="tiles reference-parts">`, `href="Mode.html"`, `href="_schema.html"`)
	mustNotHave(t, "reference landing", main, `href="_schema.ui.panel.html"`)
	// A gathering group names its pages; the Schema tile names the packages
	// its page lists.
	mustHave(t, "reference landing", main, `Types</span><span class="tile-text">Mode, Port, Server, Tls</span>`, `Schema</span><span class="tile-text">ui, std/core, std/spec, std/schema, …</span>`)
	if i, j := strings.Index(main, `id="part-api"`), strings.Index(main, `id="part-schema"`); i < 0 || j < i {
		t.Error("the landing page doesn't list the API before the Schema")
	}
	mustHave(t, "reference landing nav", regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(landing), `<li><a href="_reference.html" aria-current="true">`)
	mustHave(t, "reference crumb", f["Server.html"], `<nav class="crumbs" aria-label="Breadcrumb"><ol><li><a href="_reference.html">Reference</a></li></ol></nav>`)
	if strings.Contains(f["Server.html"], `<nav class="tabs"`) {
		t.Error("the Reference is offered as a tab of the top bar")
	}

	// A tree without std/schema has no Schema part, and its API reference
	// no part headings.
	pet := siteFiles(t, site(t, entries["petstore"]))
	for p, h := range pet {
		if strings.HasPrefix(p, "_schema") || strings.Contains(h, `class="nav-part"`) {
			t.Errorf("petstore: %s has the schema reference or a part heading", p)
		}
	}

	// The commands of the lenses' tree are in the Reference's CLI part.
	_, lf := lensFiles(t, kite)
	cmd := lf["explore/kite.cli.sync.html"]
	if !refLinkRe.MatchString(cmd) {
		t.Error("command page: the Reference isn't marked current")
	}
	mustHave(t, "command's section", lf["explore/kite.cli.html"], `href="kite.cli.sync.html"`)
}

// The landing page shows what goes inside what, then each package's
// kinds, annotations, flags by group and categories, with their anchors.
func TestSchemaLanding(t *testing.T) {
	t.Parallel()
	s := site(t, schemaTree)
	f := siteFiles(t, s)
	h := mainOf(f["_schema.html"])
	mustHave(t, "landing", h,
		`id="schema-tree"`, `What goes inside what`,
		// The tree: block at a file's top, panel in it, its controls.
		`<span class="tree-cat"><a class="ref" href="_schema.html#doc.block">block</a></span>`,
		`href="_schema.ui.panel.html"><code>panel</code></a>`,
		`<span class="tree-cat"><a class="ref" href="_schema.html#ui.control">control</a></span>`,
		// The package's parts.
		`id="ui"`, `id="ui--kinds"`, `id="ui--annotations"`, `id="ui--flags"`, `id="ui--categories"`,
		`<code>@shortcut(keys: String)</code>`,
		`<tr id="ui.primary">`, `<code>&#34;variant&#34;</code>`, `<tr id="ui.hidden">`,
		`<li id="ui.control">`,
		`A screen made of controls.`,
	)
	// A category's kinds are listed once, where the tree first meets it,
	// and its name alone links that place wherever it's met again: a
	// transition holds the conditions a rule lists.
	tree := h[strings.Index(h, `id="schema-tree"`):strings.Index(h, `id="ui"`)]
	if n := strings.Count(tree, `href="_schema.spec.while.html"`); n != 1 {
		t.Errorf("while is listed %d times in the tree", n)
	}
	mustHave(t, "tree", tree, `<li id="tree-spec.condition">`, `<span class="tree-cat tree-again"><a class="ref" href="#tree-spec.condition">condition</a></span>`)
	if strings.Count(tree, `id="tree-spec.condition"`) != 1 {
		t.Error("condition's first place isn't one")
	}
	// A group's flags before the flags of no group.
	if strings.Index(h, `id="ui.secondary"`) > strings.Index(h, `id="ui.hidden"`) {
		t.Error("the flags of no group come before a group's")
	}
	// The core packages are listed too, each once.
	if strings.Count(h, `id="spec"`) != 1 || strings.Count(h, `id="doc"`) != 1 {
		t.Error("std/spec or std/doc isn't listed once")
	}
}

// A kind's page: its icon and docs, both forms, the summary rows, its
// parameters and fields, its example in tabs, the rules that check it with
// their codes, and its uses.
func TestKindPage(t *testing.T) {
	t.Parallel()
	s := site(t, schemaTree)
	f := siteFiles(t, s)
	panel := f["_schema.ui.panel.html"]
	mustHave(t, "panel title", panel, `<h1 class="page-title"><svg class="icon title-icon"`)
	h := mainOf(panel)
	mustHave(t, "panel", h,
		`<p class="lead">A screen made of controls.</p>`,
		`<dt>.heron</dt>`, `<dt>.heron.md</dt>`, `&lt;panel id=&#34;name&#34; title=&#34;…&#34;&gt;…&lt;/panel&gt;`,
		`<dt>Layer</dt><dd>Contract</dd>`,
		`<dt>Belongs to</dt><dd><a class="ref" href="_schema.html#doc.block"><code>block</code></a></dd>`,
		`<dt>Goes inside</dt><dd>any kind that accepts <a class="ref" href="_schema.html#doc.block"><code>block</code></a></dd>`,
		`<span class="hold-group"><a class="ref" href="_schema.html#ui.control"><code>control</code></a>: <a class="ref" href="_schema.ui.button.html"><code>button</code></a>, <a class="ref" href="_schema.ui.input.html"><code>input</code></a></span>`,
		`other: <a class="ref" href="_schema.ui.footer.html"><code>footer</code></a> <span class="mark">at most 1</span>`,
		`id="ui.panel.params"`, `<code class="fname">title</code>`,
		`id="ui.panel.example"`, `role="tablist" aria-label="Example forms"`, `>.heron</button>`, `>.heron.md</button>`, `>Rendered</button>`,
		`id="ui.panel.checked_by"`, `<code class="code-id">footer</code>`,
		`id="ui.panel.used_in"`, `1 node of the tree`,
	)
	button := mainOf(f["_schema.ui.button.html"])
	mustHave(t, "button", button,
		`<dt>Annotations</dt><dd><a class="ref" href="_schema.ui.shortcut.html"><code>@shortcut</code></a>`,
		`<span class="any-node">any node: `,
		`<dt>Flags</dt><dd><span class="hold-group"><code>&#34;variant&#34;</code>: <a class="ref" href="_schema.html#ui.primary"><code>&lt;primary&gt;</code></a>`,
		`<code>&lt;hidden&gt;</code>`,
	)
	// A footer is held by a panel, and its example stands in one.
	footer := mainOf(f["_schema.ui.footer.html"])
	mustHave(t, "footer", footer, `<dt>Goes inside</dt><dd><a class="ref" href="_schema.ui.panel.html"><code>panel</code></a></dd>`, `panel_example`)
	// The fields a kind's body declares.
	mustHave(t, "input", mainOf(f["_schema.ui.input.html"]), `id="ui.input.fields"`, `<code class="fname">placeholder</code>`)
	// References name categories by their names, never expanded.
	rule := mainOf(f["_schema.spec.rule.html"])
	mustHave(t, "rule", rule, `<dt>References</dt><dd><a class="ref" href="_schema.html#spec.motivation"><code>motivation</code></a>, <a class="ref" href="_schema.spec.actor.html"><code>actor</code></a>`)
	cmd := mainOf(f["_schema.spec.command.html"])
	mustHave(t, "command", cmd, `<dt>References</dt><dd><a class="ref" href="_schema.html#spec.touchable"><code>touchable</code></a></dd>`)
}

// Every example on a kind page checks clean in each form it shows, and
// the rendered tab is the renderer's own view, inert.
func TestGeneratedExamples(t *testing.T) {
	t.Parallel()
	s := site(t, entries["site"])
	shown := 0
	for _, p := range s.schema.pkgs {
		for _, k := range p.kinds {
			ex := s.example(k)
			if ex == nil {
				continue
			}
			shown++
			dir := t.TempDir()
			for _, form := range []struct{ file, src string }{{"index.heron", ex.heron}, {"example.heron.md", ex.md}} {
				if form.src == "" {
					continue
				}
				d := filepath.Join(dir, strings.ReplaceAll(form.file, ".", "_"))
				os.MkdirAll(d, 0o755)
				idx := ex.imports
				if form.file == "index.heron" {
					idx += form.src + "\n"
				} else {
					idx += "include(\"./example.heron.md\")\n"
					os.WriteFile(filepath.Join(d, form.file), []byte(form.src+"\n"), 0o644)
				}
				os.WriteFile(filepath.Join(d, "index.heron"), []byte(idx), 0o644)
				id, _ := resolve.Canonical(filepath.Join(d, "index.heron"))
				if res := check.NewSession().Check(id); res.Diags.HasErrors() {
					t.Errorf("%s: the %s example doesn't check: %v", k.Path(), form.file, res.Diags)
				}
			}
			if strings.Contains(ex.rendered, ` id="`) || strings.Contains(ex.rendered, `<a `) {
				t.Errorf("%s: the rendered example has ids or links", k.Path())
			}
		}
	}
	if shown < 40 {
		t.Errorf("only %d kinds of the spec's packages have an example", shown)
	}
	// A use case checks clean only with its actor, and a scenario with the
	// rule it illustrates: each stands after the node it references.
	for path, want := range map[string]string{
		"spec.usecase":  "usecase_example: usecase(actor_ref)",
		"spec.success":  "usecase_example: usecase(actor_ref)",
		"spec.scenario": "scenario_example: scenario(rule_ref)",
		"types.error":   "error_example: error(400)",
	} {
		var k *resolve.Node
		for _, p := range s.schema.pkgs {
			for _, x := range p.kinds {
				if x.Path() == path {
					k = x
				}
			}
		}
		if ex := s.example(k); k == nil || ex == nil || !strings.Contains(ex.heron, want) {
			t.Errorf("%s: the example lacks %q", path, want)
		}
	}
}

// An annotation's page: its signature, what it attaches to, whether it's
// repeatable, its parameters and the rules that check it.
func TestAnnotationPage(t *testing.T) {
	t.Parallel()
	f := siteFiles(t, site(t, schemaTree))
	h := mainOf(f["_schema.ui.shortcut.html"])
	mustHave(t, "shortcut", h, `<figcaption class="code-title"><span>index.heron</span>`,
		`<dt>Attaches to</dt><dd><a class="ref" href="_schema.html#ui.control"><code>control</code></a></dd>`,
		`<dt>Repeatable</dt><dd>No</dd>`, `<code class="fname">keys</code>`, `id="ui.shortcut.checked_by"`, `id="rules.one_shortcut--ui.shortcut"`)
	mustHave(t, "@shortcut title", f["_schema.ui.shortcut.html"], `<h1 class="page-title">@shortcut</h1>`)
	touch := mainOf(f["_schema.spec.touch.html"])
	mustHave(t, "touch", touch, `<dt>Attaches to</dt><dd>any node</dd>`, `std/spec/package.heron`)
	cov := mainOf(f["_schema.schema.highlight.html"])
	mustHave(t, "highlight", cov, `<dt>Repeatable</dt><dd>No</dd>`)
}

// A type page shows its fields in three tabs: the field table with nested
// types opening in place, every field by its dotted path with its own
// anchor, and the declaration beside a value of it that checks.
func TestTypeViews(t *testing.T) {
	t.Parallel()
	s := site(t, schemaTree)
	f := siteFiles(t, s)
	h := mainOf(f["Server.html"])
	mustHave(t, "server", h,
		`role="tablist" aria-label="Field views"`,
		`<button type="button" role="tab" id="views-Server-fields-tab" aria-controls="views-Server-fields" aria-selected="true">Fields</button>`,
		`>Flat</button>`, `>Example</button>`,
		`<details class="nested-fields"><summary>Fields</summary>`,
		`<tr id="Server:tls.cert">`, `<code class="fname">tls.cert</code>`,
		`<tr id="Server:ports[].number">`,
		`<code>STRICT</code> <code>LAX</code>`,
		`<div class="type-example">`,
	)
	// The fields of fields are in the search index, by their paths.
	found := false
	for _, e := range s.Search() {
		if e.Title == "Server.tls.cert" && strings.HasSuffix(e.URL, "#Server:tls.cert") {
			found = true
		}
	}
	if !found {
		t.Error("Server.tls.cert isn't in the search index")
	}
	// The value checks, in a copy of the tree.
	dir := t.TempDir()
	src, _ := os.ReadFile(schemaTree)
	var tr *resolve.Node
	for _, x := range s.types {
		if x.Name == "Server" {
			tr = x
		}
	}
	v := s.typeValue(tr)
	if !strings.Contains(v, "tls = Tls(") || !strings.Contains(v, "ports = [Port(number = 0)]") {
		t.Errorf("the example value is %q", v)
	}
	os.WriteFile(filepath.Join(dir, "index.heron"), append(src, []byte("\n"+v+"\n")...), 0o644)
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	if res := check.NewSession().Check(id); res.Diags.HasErrors() {
		t.Errorf("the example value doesn't check: %v", res.Diags)
	}
}

// The search index holds the kinds, annotations, flags and categories of
// the standard packages, by their names as they're written.
func TestSchemaSearch(t *testing.T) {
	t.Parallel()
	s := site(t, schemaTree)
	want := map[string]string{"rule": "_schema.spec.rule.html", "@touch": "_schema.spec.touch.html", "<security>": "_schema.html#spec.security", "block": "_schema.html#doc.block"}
	for _, e := range s.Search() {
		if u, ok := want[e.Title]; ok && e.URL == u {
			delete(want, e.Title)
		}
	}
	for k := range want {
		t.Errorf("%s isn't in the search index", k)
	}
}

// The agent export writes a file per schema package, each kind as its
// signature and its summary's rows as key: value lines.
func TestSchemaAgentExport(t *testing.T) {
	t.Parallel()
	id, _ := resolve.Canonical(schemaTree)
	res := check.NewSession().Check(id)
	files, err := Agents(res.Tree, res.Checker, AgentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]string{}
	for _, f := range files {
		by[f.Path] = string(f.Content)
	}
	ui := by["_schema.ui.md"]
	mustHave(t, "ui export", ui, "### panel(title: String)\n", "layer: contract\n", "belongs to: `block`\n", "goes inside: any kind that accepts `block`\n",
		"holds: `control` (`button`, `input`); other (`footer` (at most 1)); prose\n", "### @shortcut(keys: String)\n", "attaches to: `control`\n", "### <primary>\n", "group: \"variant\"\n")
	mustHave(t, "spec export", by["_schema.spec.md"], "### rule(refs<variadic>?: Ref(Any))\n", "references: `motivation`, `actor`, `part`, `assumption`, `feature`\n")
	mustHave(t, "index", by[AgentIndex], "## Schema", "(_schema.ui.md)")
}

// Without a theme the top bar shows the title alone and pages link no
// icon; a theme's logo and icon, each with its light version, brand the
// site, the title kept for screen readers where the logo holds the name.
func TestBrandMarks(t *testing.T) {
	t.Parallel()
	f := siteFiles(t, site(t, schemaTree))
	if p := f["Server.html"]; strings.Contains(p, `<img class="mark`) || strings.Contains(p, `rel="icon"`) {
		t.Errorf("a site without a theme shows a mark or an icon")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ThemeFile), []byte(`{"logo": "a.svg", "logoLight": "b.svg", "wordmark": true, "icon": "i.svg", "iconLight": "j.svg"}`), 0o644)
	for _, n := range []string{"a.svg", "b.svg", "i.svg", "j.svg"} {
		os.WriteFile(filepath.Join(dir, n), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644)
	}
	th, err := LoadTheme(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := site(t, schemaTree)
	s.Theme = th
	mark, cls := s.logoMark()
	if cls != "logo wordmark" || !strings.Contains(mark, `src="_assets/theme/a.svg"`) || !strings.Contains(mark, `class="mark mark-light" src="_assets/theme/b.svg"`) {
		t.Errorf("the theme's logo shows as %q %q", cls, mark)
	}
	mustHave(t, "icon", s.favicon(), `<link rel="icon" href="_assets/theme/i.svg">`, `href="_assets/theme/j.svg" media="(prefers-color-scheme: light)"`)
}

// An overloaded kind has one page with each of its signatures; an error's
// page lists the override annotations, qualified where their names alone
// are shared, and its severity flags by their group; its example is the
// new form and checks clean.
func TestOverloadedKindPage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := `import("std/schema@1", "std/types@1", "std/doc@1", "std/proto@1", "std/sparrow@1", "std/jsonrpc@1", "std/site@1")

site {
  schema = ["std/*"]
}

/// A request the store can't serve.
StoreError: error(400) {
  title = "the store can't serve it"
}
`
	if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	s := site(t, filepath.Join(dir, "index.heron"))
	f := siteFiles(t, s)
	h := mainOf(f["_schema.types.error.html"])
	mustHave(t, "error", h,
		`id="types.error.signatures"`,
		`id="types.error.signature-1"`, `error(status: Int, id?: String, status_text?: String)`,
		`id="types.error.signature-2"`, `error(extends: Ref(error), status?: Int, id?: String, status_text?: String)`,
		`id="types.error.signature-2.title"`,
		`<code>@exit</code>`, `<code>@proto.status</code>`, `<code>@sparrow.status</code>`, `<code>@code</code>`,
		`<code>&#34;severity&#34;</code>: <a class="ref" href="_schema.html#types.warning"><code>&lt;warning&gt;</code></a>`,
		`id="types.error.example"`, `error_example</span><span class="tk-punct">:</span> <span class="tk-kw">error</span><span class="tk-punct">(</span><span class="tk-num">400</span>`,
	)
	if n := strings.Count(f["_schema.html"], `href="_schema.types.error.html"`); n == 0 {
		t.Error("the landing page doesn't link error")
	}
	if p := mainOf(f["_schema.proto.status.html"]); !strings.Contains(p, `<h1 class="page-title">@proto.status</h1>`) && !strings.Contains(f["_schema.proto.status.html"], `@proto.status</h1>`) {
		t.Error("proto's status page isn't titled @proto.status")
	}
}

// The schema reference lists the tree's own packages, and of the packages
// it imports only those the site block's schema names, by import path or
// by a prefix ending in `*`; a standard package named but not imported is
// listed at its newest major, one the tree imports at the major it
// imports, never at both.
func TestSchemaPackagesNamed(t *testing.T) {
	t.Parallel()
	groups := func(schema string) []string {
		dir := t.TempDir()
		src := `import("std/schema@1", "std/doc@1", "std/site@1", "std/types@1")

ui: package(version = "1.0") {
  /// A screen.
  panel: kind {
    accept(prose)
  }
}
` + schema
		if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		s := site(t, filepath.Join(dir, "index.heron"))
		var out []string
		if s.schema != nil {
			for _, p := range s.schema.pkgs {
				out = append(out, p.name+"@"+strconv.Itoa(p.major))
			}
		}
		return out
	}
	for _, c := range []struct{ schema, want string }{
		{"", "ui@0"},
		{"site {\n  reference = false\n  schema = [\"std/*\"]\n}\n", ""},
		{"site {\n  schema = [\"std/doc\", \"std/ht*\"]\n}\n", "ui@0 std/doc@1 std/http@2"},
		{"site {\n  schema = [\"std/types\", \"std/sparrow\"]\n}\n", "ui@0 std/types@1 std/sparrow@2"},
	} {
		if got := strings.Join(groups(c.schema), " "); got != c.want {
			t.Errorf("%q: the reference lists %q, want %q", c.schema, got, c.want)
		}
	}
}
