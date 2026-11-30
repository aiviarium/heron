package lsp_test

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/tools/lsp/lsptest"
)

const indexSrc = `import("std/doc@1", "std/types@1")
include("./model.heron")

let greeting = "hi"

/// The guide to the store.
guide: section {
  | Read [the order](#Order) and $greeting.
}
`

const modelSrc = `/// An order someone places.
Order: type {
  /// Its id.
  id: String
}
`

type fixture struct {
	c                  *lsptest.Client
	dir                string
	indexURI, modelURI string
}

func newFixture(t *testing.T) *fixture {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "index.heron"), indexSrc)
	write(t, filepath.Join(dir, "model.heron"), modelSrc)
	c := start(t, dir)
	f := &fixture{c: c, dir: dir, indexURI: lsptest.FileURI(filepath.Join(dir, "index.heron")), modelURI: lsptest.FileURI(filepath.Join(dir, "model.heron"))}
	c.Open(f.indexURI, indexSrc)
	noDiagnostics(t, c, "fixture")
	return f
}

func pos(uri string, p lsptest.Position) map[string]any {
	return map[string]any{"textDocument": map[string]any{"uri": uri}, "position": p}
}

type location struct {
	URI   string        `json:"uri"`
	Range lsptest.Range `json:"range"`
}

func TestHoverShowsDocs(t *testing.T) {
	f := newFixture(t)
	var h struct {
		Contents struct{ Value string }
	}
	if err := f.c.Call("textDocument/hover", pos(f.indexURI, lsptest.At(indexSrc, "Order", 0, 1)), &h); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Order: type", "An order someone places.", "kind `type`", " · model.heron"} {
		if !strings.Contains(h.Contents.Value, want) {
			t.Errorf("hover lacks %q:\n%s", want, h.Contents.Value)
		}
	}
	// A file is named relative to the workspace, never by where the
	// server keeps it.
	if strings.Contains(h.Contents.Value, f.dir) {
		t.Errorf("hover names the server's folder:\n%s", h.Contents.Value)
	}
	// On a local, the let.
	if err := f.c.Call("textDocument/hover", pos(f.indexURI, lsptest.At(indexSrc, "$greeting", 0, 2)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, `let greeting = "hi"`) {
		t.Errorf("hover on a local: %s", h.Contents.Value)
	}
}

func TestDefinitionAcrossFilesAndFromImportStrings(t *testing.T) {
	f := newFixture(t)
	var locs []location
	if err := f.c.Call("textDocument/definition", pos(f.indexURI, lsptest.At(indexSrc, "#Order", 0, 2)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != f.modelURI || locs[0].Range.Start.Line != 1 {
		t.Fatalf("definition of a link: %+v", locs)
	}
	// From the include string to the file.
	if err := f.c.Call("textDocument/definition", pos(f.indexURI, lsptest.At(indexSrc, "model.heron", 0, 2)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != f.modelURI {
		t.Fatalf("definition of an include string: %+v", locs)
	}
	// From an import string into the standard package.
	if err := f.c.Call("textDocument/definition", pos(f.indexURI, lsptest.At(indexSrc, "std/doc@1", 0, 3)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != "heron:/std/doc/package.heron" {
		t.Fatalf("definition of an import string: %+v", locs)
	}
	var src struct{ Text string }
	if err := f.c.Call("heron/source", map[string]any{"uri": locs[0].URI}, &src); err != nil || !strings.Contains(src.Text, "section") {
		t.Fatalf("heron/source: %v %q", err, src.Text)
	}
	// A URI that names no file: an invalid-parameters error, as the
	// language server API's no_file says.
	if err := f.c.Call("heron/source", map[string]any{"uri": "heron:/std/nothing.heron"}, &src); err == nil || !strings.Contains(err.Error(), "no file heron:/std/nothing.heron") || !strings.Contains(err.Error(), "-32602") {
		t.Fatalf("heron/source of no file: %v", err)
	}
	// A kind in the standard package.
	if err := f.c.Call("textDocument/definition", pos(f.indexURI, lsptest.At(indexSrc, "section", 0, 2)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != "heron:/std/doc/package.heron" {
		t.Fatalf("definition of a kind: %+v", locs)
	}
}

func TestReferencesAndRename(t *testing.T) {
	f := newFixture(t)
	var locs []location
	params := pos(f.modelURI, lsptest.At(modelSrc, "Order", 0, 0))
	params["context"] = map[string]any{"includeDeclaration": true}
	if err := f.c.Call("textDocument/references", params, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 2 {
		t.Fatalf("references: %+v", locs)
	}
	var edit struct {
		Changes map[string][]struct {
			Range   lsptest.Range `json:"range"`
			NewText string        `json:"newText"`
		} `json:"changes"`
	}
	p := pos(f.indexURI, lsptest.At(indexSrc, "#Order", 0, 3))
	p["newName"] = "Purchase"
	if err := f.c.Call("textDocument/rename", p, &edit); err != nil {
		t.Fatal(err)
	}
	if len(edit.Changes[f.indexURI]) != 1 || len(edit.Changes[f.modelURI]) != 1 {
		t.Fatalf("rename edits: %+v", edit.Changes)
	}
	apply := func(src string, edits []struct {
		Range   lsptest.Range `json:"range"`
		NewText string        `json:"newText"`
	}) string {
		sort.Slice(edits, func(i, j int) bool { return edits[i].Range.Start.Line > edits[j].Range.Start.Line })
		lines := strings.Split(src, "\n")
		for _, e := range edits {
			l := lines[e.Range.Start.Line]
			lines[e.Range.Start.Line] = l[:e.Range.Start.Character] + e.NewText + l[e.Range.End.Character:]
		}
		return strings.Join(lines, "\n")
	}
	newIndex, newModel := apply(indexSrc, edit.Changes[f.indexURI]), apply(modelSrc, edit.Changes[f.modelURI])
	if !strings.Contains(newIndex, "(#Purchase)") || !strings.Contains(newModel, "Purchase: type") {
		t.Fatalf("renamed:\n%s\n%s", newIndex, newModel)
	}
	f.c.Replace(f.indexURI, newIndex)
	f.c.Open(f.modelURI, newModel)
	noDiagnostics(t, f.c, "after the rename")

	// A standard declaration can't be renamed.
	p = pos(f.indexURI, lsptest.At(newIndex, "section", 0, 1))
	p["newName"] = "chapter"
	if err := f.c.Call("textDocument/rename", p, &edit); err == nil {
		t.Fatal("renaming std's section should fail")
	}
}

type completionList struct {
	Items []struct {
		Label  string `json:"label"`
		Detail string `json:"detail"`
	} `json:"items"`
}

func (l completionList) labels() []string {
	var out []string
	for _, it := range l.Items {
		out = append(out, it.Label)
	}
	return out
}

func (l completionList) has(s string) bool {
	for _, it := range l.Items {
		if it.Label == s {
			return true
		}
	}
	return false
}

func complete(t *testing.T, c *lsptest.Client, uri string, p lsptest.Position, trigger string) completionList {
	t.Helper()
	params := pos(uri, p)
	if trigger != "" {
		params["context"] = map[string]any{"triggerKind": 2, "triggerCharacter": trigger}
	} else {
		params["context"] = map[string]any{"triggerKind": 1}
	}
	var l completionList
	if err := c.Call("textDocument/completion", params, &l); err != nil {
		t.Fatal(err)
	}
	for _, it := range l.Items {
		if strings.TrimSpace(it.Label) == "" {
			t.Fatalf("an empty label: %+v", l.Items)
		}
	}
	return l
}

func TestCompletion(t *testing.T) {
	f := newFixture(t)
	// A plain word in prose never completes.
	if l := complete(t, f.c, f.indexURI, lsptest.At(indexSrc, "Read", 0, 2), ""); len(l.Items) != 0 {
		t.Errorf("a plain prose word completed: %v", l.labels())
	}
	if l := complete(t, f.c, f.indexURI, lsptest.At(indexSrc, "the order", 0, 4), ""); len(l.Items) != 0 {
		t.Errorf("link text completed: %v", l.labels())
	}
	// After $ in prose: the names in scope.
	src := strings.Replace(indexSrc, "and $greeting.", "and $", 1)
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "and $", 0, 5), "$"); !l.has("greeting") || !l.has("guide") {
		t.Errorf("after $: %v", l.labels())
	}
	// In a link's destination: node paths.
	src = strings.Replace(indexSrc, "(#Order)", "(#O)", 1)
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "(#O", 0, 3), ""); !l.has("Order") {
		t.Errorf("in a link: %v", l.labels())
	}
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "(#O", 0, 2), "#"); !l.has("Order") {
		t.Errorf("after #: %v", l.labels())
	}
	// In a short link: node paths, and the names below a path.
	src = strings.Replace(indexSrc, "and $greeting.", "and [Ord].", 1)
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "[Ord]", 0, 4), ""); !l.has("Order") {
		t.Errorf("in a short link: %v", l.labels())
	}
	src = strings.Replace(indexSrc, "and $greeting.", "and [`Order.", 1)
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "[`Order.", 0, 8), "."); !l.has("id") {
		t.Errorf("in a short link's path: %v", l.labels())
	}
	// Kinds and types after a colon.
	src = indexSrc + "intro: \n"
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "intro: ", 0, 7), ":"); !l.has("section") || !l.has("String") {
		t.Errorf("after a colon: %v", l.labels())
	}
	// Annotations after @.
	src = indexSrc + "@\nintro: section\n"
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "@\n", 0, 1), "@"); !l.has("lint") {
		t.Errorf("after @: %v", l.labels())
	}
	// Members after a dot.
	src = indexSrc + "x: String = Order.\n"
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "Order.\n", 0, 6), "."); !l.has("id") {
		t.Errorf("after a dot: %v", l.labels())
	}
	// Standard packages in an import string.
	src = strings.Replace(indexSrc, `"std/types@1")`, `"std/types@1", "s")`, 1)
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, `"s")`, 0, 2), ""); !l.has("std/spec@1") {
		t.Errorf("in an import: %v", l.labels())
	}
	// Files beside the importing file in an include string.
	src = strings.Replace(indexSrc, `"./model.heron"`, `"./"`, 1)
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, `"./"`, 0, 3), "/"); !l.has("./model.heron") {
		t.Errorf("in an include: %v", l.labels())
	}
	// The directives where a member starts at a file's root.
	src = indexSrc + "\nin\n"
	f.c.Replace(f.indexURI, src)
	if l := complete(t, f.c, f.indexURI, lsptest.At(src, "\nin\n", 0, 3), ""); !l.has("import") || !l.has("include") {
		t.Errorf("at a member start: %v", l.labels())
	}
	// The fields a body's schema declares.
	src = strings.Replace(modelSrc, "  id: String\n", "  id: String\n  \n", 1)
	f.c.Open(f.modelURI, src)
	l := complete(t, f.c, f.modelURI, lsptest.At(src, "  \n", 0, 2), "")
	if len(l.Items) == 0 {
		t.Errorf("a member start completes nothing")
	}
}

func TestFormattingTokensSymbolsFolding(t *testing.T) {
	f := newFixture(t)
	messy := strings.Replace(indexSrc, "  | Read", "      | Read", 1)
	f.c.Replace(f.indexURI, messy)
	var edits []struct {
		NewText string `json:"newText"`
	}
	if err := f.c.Call("textDocument/formatting", map[string]any{"textDocument": map[string]any{"uri": f.indexURI}, "options": map[string]any{}}, &edits); err != nil {
		t.Fatal(err)
	}
	if len(edits) != 1 || edits[0].NewText != indexSrc {
		t.Fatalf("formatting: %+v", edits)
	}
	f.c.Replace(f.indexURI, indexSrc)
	var toks struct{ Data []int }
	if err := f.c.Call("textDocument/semanticTokens/full", map[string]any{"textDocument": map[string]any{"uri": f.indexURI}}, &toks); err != nil {
		t.Fatal(err)
	}
	if len(toks.Data) == 0 || len(toks.Data)%5 != 0 {
		t.Fatalf("semantic tokens: %v", toks.Data)
	}
	var syms []struct {
		Name     string
		Children []struct{ Name string }
	}
	if err := f.c.Call("textDocument/documentSymbol", map[string]any{"textDocument": map[string]any{"uri": f.indexURI}}, &syms); err != nil {
		t.Fatal(err)
	}
	if len(syms) != 1 || syms[0].Name != "guide" {
		t.Fatalf("symbols: %+v", syms)
	}
	var folds []struct{ StartLine, EndLine int }
	if err := f.c.Call("textDocument/foldingRange", map[string]any{"textDocument": map[string]any{"uri": f.indexURI}}, &folds); err != nil {
		t.Fatal(err)
	}
	if len(folds) == 0 {
		t.Fatal("no folding ranges")
	}
}

// Definition and hover on a short link's path answer for the node it
// resolves to, by suffix too.
func TestShortLinkDefinitionAndHover(t *testing.T) {
	const src = `import("std/doc@1")

checkout: section {
  /// The sum of an order's lines.
  total: term {{ The sum of an order's lines. }}
}

refunds: section {
  | A refund never exceeds the [total], nor [` + "`checkout.total`" + `].
}
`
	dir := t.TempDir()
	write(t, filepath.Join(dir, "index.heron"), src)
	c := start(t, dir)
	uri := lsptest.FileURI(filepath.Join(dir, "index.heron"))
	c.Open(uri, src)
	noDiagnostics(t, c, "short links")
	for _, at := range []lsptest.Position{lsptest.At(src, "[total]", 0, 2), lsptest.At(src, "checkout.total`", 0, 10)} {
		var locs []location
		if err := c.Call("textDocument/definition", pos(uri, at), &locs); err != nil {
			t.Fatal(err)
		}
		if len(locs) != 1 || locs[0].Range.Start.Line != 4 {
			t.Fatalf("definition of a short link at %+v: %+v", at, locs)
		}
		var h struct {
			Contents struct{ Value string }
		}
		if err := c.Call("textDocument/hover", pos(uri, at), &h); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.Contents.Value, "The sum of an order's lines.") {
			t.Errorf("hover on a short link: %s", h.Contents.Value)
		}
	}
}

// Prose is authored text: the semantic tokens of a prose file's text,
// its heading and its elements' words are never keywords, variables,
// numbers or types; Markdown's marks are operators.
func TestProseSemanticTokens(t *testing.T) {
	const idx = `import("std/doc@1")

include("./guide.heron.md")
`
	const md = `# Refunds for orders {#refunds}

Refunds are asked for if the order is paid, and then in 2 days.

<warning @lens="user">It can't be undone for in let.</warning>
`
	dir := t.TempDir()
	write(t, filepath.Join(dir, "index.heron"), idx)
	write(t, filepath.Join(dir, "guide.heron.md"), md)
	c := start(t, dir)
	uri := lsptest.FileURI(filepath.Join(dir, "guide.heron.md"))
	c.Open(uri, md)
	var toks struct{ Data []int }
	if err := c.Call("textDocument/semanticTokens/full", map[string]any{"textDocument": map[string]any{"uri": uri}}, &toks); err != nil {
		t.Fatal(err)
	}
	// The server's legend: type 1 is "type", 8 "variable", 15 "keyword"
	// and 19 "number".
	code := map[int]string{1: "type", 8: "variable", 15: "keyword", 19: "number"}
	line := 0
	for i := 0; i+4 < len(toks.Data); i += 5 {
		line += toks.Data[i]
		if k, ok := code[toks.Data[i+3]]; ok {
			t.Errorf("line %d: a %s token in prose", line, k)
		}
	}
}

// Definition and hover on a kind element's name answer for its kind, and
// on a `<ref to="…">` target for the node it resolves to.
func TestElementDefinitionAndHover(t *testing.T) {
	const src = `import("std/doc@1")

checkout: section {
  /// The sum of an order's lines.
  total: term {{ The sum of an order's lines. }}
}

refunds: section {
  | A refund never exceeds the <ref to="total"/>. <warning>It can't be undone.</warning>
}
`
	dir := t.TempDir()
	write(t, filepath.Join(dir, "index.heron"), src)
	c := start(t, dir)
	uri := lsptest.FileURI(filepath.Join(dir, "index.heron"))
	c.Open(uri, src)
	noDiagnostics(t, c, "elements")
	var locs []location
	if err := c.Call("textDocument/definition", pos(uri, lsptest.At(src, `"total"`, 0, 2)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].Range.Start.Line != 4 {
		t.Fatalf("definition of a ref target: %+v", locs)
	}
	if err := c.Call("textDocument/definition", pos(uri, lsptest.At(src, "<warning>", 0, 2)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != "heron:/std/doc/package.heron" {
		t.Fatalf("definition of an element's name: %+v", locs)
	}
	var h struct {
		Contents struct{ Value string }
	}
	if err := c.Call("textDocument/hover", pos(uri, lsptest.At(src, `"total"`, 0, 2)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "The sum of an order's lines.") {
		t.Errorf("hover on a ref target: %s", h.Contents.Value)
	}
}

// Inside an icon mark's string the names of the tree's icons complete, and
// a hover shows the icon's picture.
func TestIconCompletionAndHover(t *testing.T) {
	f := newFixture(t)
	src := strings.Replace(indexSrc, `import("std/doc@1", "std/types@1")`, `import("std/doc@1", "std/types@1", "std/site@1")`, 1)
	src = strings.Replace(src, "guide: section {", "@icon(\"book-o\")\nguide: section {", 1)
	f.c.Replace(f.indexURI, src)
	l := complete(t, f.c, f.indexURI, lsptest.At(src, `"book-o"`, 0, 7), "")
	if !l.has("book-open") || !l.has("compass") {
		t.Errorf("in an icon mark: %v", l.labels())
	}
	src = strings.Replace(src, `@icon("book-o")`, `@icon("book-open")`, 1)
	f.c.Replace(f.indexURI, src)
	var h struct {
		Contents struct{ Value string }
	}
	if err := f.c.Call("textDocument/hover", pos(f.indexURI, lsptest.At(src, `"book-open"`, 0, 3)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "![book-open](data:image/svg+xml;base64,") || !strings.Contains(h.Contents.Value, "icon `book-open`") {
		t.Errorf("hover on an icon mark: %s", h.Contents.Value)
	}
}

// In a rule's signature, completion offers the nodes of the kinds a rule's
// references may name, features among them, in a command's the kinds in
// spec.touchable, and in an op's first place types too; hover on a node
// names each reference with what it means, and the feature it stands in.
func TestReferenceCompletionAndHover(t *testing.T) {
	dir := t.TempDir()
	src := `import("std/doc@1", "std/types@1")

fast: goal {{ Refunds are quick. }}

desk: part {{ The support console. }}

window: term {{ The 30 days after capture. }}

late: rule(desk, fast) {
  must {{ reject a refund past the [window] }}
}

other: rule(d) {
  must {{ wait }}
}

Refund: type {
  amount: Int
}

c: command("refund", l)

shop: api {
  @see(fast)
  refund(): op(R, late)
}

safety: feature<security> {{ What keeps refunds safe. }}

refunds: feature(fast, customer) {
  in_refunds: rule(desk, safety) {
    must {{ refund to the card }}
  }
}

customer: actor {{ Someone who paid. }}
`
	write(t, filepath.Join(dir, "index.heron"), src)
	c := start(t, dir)
	uri := lsptest.FileURI(filepath.Join(dir, "index.heron"))
	c.Open(uri, src)
	l := complete(t, c, uri, lsptest.At(src, "rule(d)", 0, 6), "")
	if !l.has("desk") || !l.has("fast") || !l.has("safety") || l.has("window") || l.has("late") {
		t.Errorf("in a rule's references: %v", l.labels())
	}
	l = complete(t, c, uri, lsptest.At(src, `"refund", l)`, 0, 11), "")
	if !l.has("late") || !l.has("other") || l.has("fast") || l.has("Refund") {
		t.Errorf("in a command's references: %v", l.labels())
	}
	l = complete(t, c, uri, lsptest.At(src, "op(R", 0, 4), "")
	if !l.has("Refund") || !l.has("late") || l.has("fast") {
		t.Errorf("in an op's first place: %v", l.labels())
	}
	var h struct {
		Contents struct{ Value string }
	}
	if err := c.Call("textDocument/hover", pos(uri, lsptest.At(src, "late:", 0, 1)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "references `desk` (subject), `fast` (serves)") {
		t.Errorf("hover on a rule:\n%s", h.Contents.Value)
	}
	if err := c.Call("textDocument/hover", pos(uri, lsptest.At(src, "refund():", 0, 1)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "references `late` (carries out), `fast` (see also)") {
		t.Errorf("hover on an op:\n%s", h.Contents.Value)
	}
	// A rule in a feature names it, and the feature it joins.
	if err := c.Call("textDocument/hover", pos(uri, lsptest.At(src, "in_refunds:", 0, 1)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "in feature `refunds`") || !strings.Contains(h.Contents.Value, "references `desk` (subject), `safety` (joins)") {
		t.Errorf("hover on a rule in a feature:\n%s", h.Contents.Value)
	}
	if err := c.Call("textDocument/hover", pos(uri, lsptest.At(src, "refunds: feature", 0, 1)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "references `fast` (serves), `customer` (for)") {
		t.Errorf("hover on a feature:\n%s", h.Contents.Value)
	}
}

// Hover on a kind declared with `references` names each kind and category
// on the list, linked to its declaration; a category stays one name, as
// std/spec's motivation on a rule, never the kinds in it.
func TestHoverReferenceCategories(t *testing.T) {
	dir := t.TempDir()
	src := `import("std/doc@1", "std/types@1", "std/schema@1")

/// Who a team rule is for.
audience: category

team_rule(refs<variadic>?: Ref(Any)): kind(in = [block], references = [spec.motivation, audience]) {
  accept(prose)
}

crew: kind(in = [block, audience]) {
  accept(prose)
}

fast: goal {{ Refunds are quick. }}

late: rule(fast) {
  must {{ reject a late refund }}
}
`
	write(t, filepath.Join(dir, "index.heron"), src)
	c := start(t, dir)
	uri := lsptest.FileURI(filepath.Join(dir, "index.heron"))
	c.Open(uri, src)
	var h struct {
		Contents struct{ Value string }
	}
	if err := c.Call("textDocument/hover", pos(uri, lsptest.At(src, "team_rule(", 0, 1)), &h); err != nil {
		t.Fatal(err)
	}
	v := h.Contents.Value
	if !strings.Contains(v, "its references name [`motivation`](heron:/std/spec/package.heron#L") || !strings.Contains(v, ") (category), [`audience`]("+uri+"#L4) (category)") {
		t.Errorf("hover on a kind with categories:\n%s", v)
	}
	if strings.Contains(v, "`goal`") || strings.Contains(v, "`crew`") {
		t.Errorf("hover expands a category:\n%s", v)
	}
	if err := c.Call("textDocument/hover", pos(uri, lsptest.At(src, "rule(fast)", 0, 1)), &h); err != nil {
		t.Fatal(err)
	}
	v = h.Contents.Value
	if !strings.Contains(v, "its references name [`motivation`](heron:/std/spec/package.heron#L") || strings.Contains(v, "[`goal`]") {
		t.Errorf("hover on std/spec's rule:\n%s", v)
	}
}

// heron/preview renders the node at the cursor from the text as typed, as
// its docs page shows it, with the stylesheet when asked, and the file's
// nodes where the cursor is on none.
func TestPreviewRequest(t *testing.T) {
	f := newFixture(t)
	type page struct {
		Path, HTML, Error, Styles string
	}
	var p page
	at := lsptest.At(indexSrc, "Read [the order]", 0, 2)
	if err := f.c.Call("heron/preview", map[string]any{"uri": f.indexURI, "position": at, "styles": true}, &p); err != nil {
		t.Fatal(err)
	}
	if p.Path != "guide" || !strings.Contains(p.HTML, "the order") || p.Error != "" || !strings.Contains(p.Styles, "--h-") {
		t.Errorf("preview of guide: %+v", page{Path: p.Path, HTML: p.HTML, Error: p.Error, Styles: p.Styles[:min(len(p.Styles), 40)]})
	}
	// The text as typed, without the stylesheet.
	edited := strings.Replace(indexSrc, "Read [the order]", "Look at [the order]", 1)
	f.c.Replace(f.indexURI, edited)
	p = page{}
	if err := f.c.Call("heron/preview", map[string]any{"uri": f.indexURI, "position": lsptest.At(edited, "Look at", 0, 2)}, &p); err != nil {
		t.Fatal(err)
	}
	if p.Path != "guide" || !strings.Contains(p.HTML, "Look at") || p.Styles != "" {
		t.Errorf("preview of the unsaved text: %+v", p)
	}
	// On no node: the file.
	p = page{}
	if err := f.c.Call("heron/preview", map[string]any{"uri": f.indexURI, "position": lsptest.Position{Line: 0, Character: 0}}, &p); err != nil {
		t.Fatal(err)
	}
	if p.Path != "" || !strings.Contains(p.HTML, "Guide") {
		t.Errorf("preview of the file: %+v", p)
	}
	if err := f.c.Call("heron/preview", map[string]any{"uri": "file:///nowhere/x.heron", "position": lsptest.Position{}}, &p); err == nil || !strings.Contains(err.Error(), "-32602") {
		t.Errorf("preview of no file: %v", err)
	}
}

// A node a macro produced is declared by the invocation that produced it:
// its definition and references land on the invocation, in the file, and
// it can't be renamed in place.
func TestMacroProducedNodes(t *testing.T) {
	src := `import("std/schema@1", "std/doc@1")

writer: actor {{ Writes the spec. }}

@lint(allow = ["macro-as-fragment"])
house_guide(author: Ref(actor)): macro = (heron)"""
  one_behaviour: rule($author) {
    should {{ state one behaviour in a rule }}
  }
  """

guide: section {
  house_guide(author = writer)
}

see: section {{ As [guide.one_behaviour] says. }}
`
	dir := t.TempDir()
	write(t, filepath.Join(dir, "index.heron"), src)
	c := start(t, dir)
	uri := lsptest.FileURI(filepath.Join(dir, "index.heron"))
	c.Open(uri, src)
	noDiagnostics(t, c, "a macro's nodes")
	at := lsptest.At(src, "one_behaviour]", 0, 2)
	var locs []location
	if err := c.Call("textDocument/definition", pos(uri, at), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != uri || locs[0].Range.Start.Line != 12 {
		t.Fatalf("definition of a produced node: %+v", locs)
	}
	if err := c.Call("textDocument/references", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": at, "context": map[string]any{"includeDeclaration": true}}, &locs); err != nil {
		t.Fatal(err)
	}
	for _, l := range locs {
		if l.URI != uri {
			t.Fatalf("a reference outside the file: %+v", locs)
		}
	}
	if err := c.Call("textDocument/rename", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": at, "newName": "two"}, nil); err == nil || !strings.Contains(err.Error(), "produced by the macro house_guide") {
		t.Fatalf("renaming a produced node: %v", err)
	}
}

// A macro's template file opens as Heron: its inserts at a value's place
// are no errors, an edit to it reaches the invocation, its inserts lead
// back to the macro's parameters, and the source string leads to it.
func TestMacroTemplateFile(t *testing.T) {
	src := `import("std/schema@1", "std/doc@1")

writer: actor {{ Writes the spec. }}

/// The house rules.
@lint(allow = ["macro-as-fragment"])
house_guide(author: Ref(actor)): macro(source = "./house_guide.macro.heron")

guide: section {
  house_guide(author = writer)
}

see: section {{ As [guide.one_behaviour] says. }}
`
	tmpl := `one_behaviour: rule($author) {
  should {{ state one behaviour in a rule }}
}
`
	dir := t.TempDir()
	write(t, filepath.Join(dir, "index.heron"), src)
	write(t, filepath.Join(dir, "house_guide.macro.heron"), tmpl)
	c := start(t, dir)
	uri := lsptest.FileURI(filepath.Join(dir, "index.heron"))
	turi := lsptest.FileURI(filepath.Join(dir, "house_guide.macro.heron"))
	c.Open(uri, src)
	c.Open(turi, tmpl)
	noDiagnostics(t, c, "a template file")

	// From the source string to the file, and from an insert back to the
	// parameter it's filled from.
	var locs []location
	if err := c.Call("textDocument/definition", pos(uri, lsptest.At(src, "house_guide.macro", 0, 2)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != turi {
		t.Fatalf("definition of a source string: %+v", locs)
	}
	if err := c.Call("textDocument/definition", pos(turi, lsptest.At(tmpl, "$author", 0, 2)), &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != uri || locs[0].Range.Start.Line != 6 {
		t.Fatalf("definition of an insert: %+v", locs)
	}
	var h struct {
		Contents struct{ Value string }
	}
	if err := c.Call("textDocument/hover", pos(turi, lsptest.At(tmpl, "$author", 0, 2)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "author: Ref(actor)") || !strings.Contains(h.Contents.Value, "parameter") {
		t.Fatalf("hover on an insert: %s", h.Contents.Value)
	}
	var toks struct{ Data []uint32 }
	if err := c.Call("textDocument/semanticTokens/full", map[string]any{"textDocument": map[string]any{"uri": turi}}, &toks); err != nil || len(toks.Data) == 0 {
		t.Fatalf("semantic tokens of a template file: %v %v", err, toks.Data)
	}

	// An edit to the template reaches the invocation.
	broken := strings.Replace(tmpl, "state one behaviour in a rule", "see [missing]", 1)
	c.Replace(turi, broken)
	if err := c.Sync(); err != nil {
		t.Fatal(err)
	}
	ds := c.AllDiagnostics()
	if len(ds[uri]) != 1 || !strings.Contains(ds[uri][0].Message, "what house_guide produced") || len(ds[turi]) != 0 {
		t.Fatalf("diagnostics after an edit to the template: %v", ds)
	}
}

// A directive's name hovers with its declaration in std/schema, and its
// arguments get its signature.
func TestDirectiveHoverAndSignatureHelp(t *testing.T) {
	f := newFixture(t)
	var h struct {
		Contents struct{ Value string }
	}
	if err := f.c.Call("textDocument/hover", pos(f.indexURI, lsptest.At(indexSrc, "include(", 0, 2)), &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "include(entries<variadic>: String): kind<directive>") || !strings.Contains(h.Contents.Value, "Joins files to the tree") {
		t.Errorf("hover on include:\n%s", h.Contents.Value)
	}
	var sh struct {
		Signatures []struct {
			Label      string
			Parameters []struct{ Label string }
		}
		ActiveParameter int
	}
	if err := f.c.Call("textDocument/signatureHelp", pos(f.indexURI, lsptest.At(indexSrc, `"std/types@1"`, 0, 1)), &sh); err != nil {
		t.Fatal(err)
	}
	if len(sh.Signatures) != 1 || !strings.HasPrefix(sh.Signatures[0].Label, "import(entries<variadic>: String, as?: Any)") || len(sh.Signatures[0].Parameters) != 2 {
		t.Errorf("signature help in import: %+v", sh)
	}
}
