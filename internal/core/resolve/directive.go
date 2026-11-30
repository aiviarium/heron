package resolve

import (
	"fmt"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// Directives are the calls the loader acts on before anything is checked:
// `import(…)` and `include(…)`. They're known before any package is
// imported, since std/schema, which declares them, is itself loaded
// through them, and their nodes leave the tree once the loader has acted.
var Directives = map[string]bool{"import": true, "include": true}

// DirectiveName names the directive a call is, "import" or "include", or
// returns "" for any other call.
func DirectiveName(m ast.Invoke) string {
	if m.N == nil {
		return ""
	}
	segs := PathSegs(m.Path().N)
	if len(segs) == 1 && Directives[segs[0]] {
		return segs[0]
	}
	return ""
}

// directive reads an `import(…)` or `include(…)` call: each positional
// argument a plain string, and `as` on an import of one entry.
func (b *builder) directive(site Site, name string, m ast.Invoke, target *Node, sc *Scope) {
	if !b.directivesAllowed(site, name, sc) {
		return
	}
	if m.Flags().N != nil {
		b.errAt(Site{File: site.File, N: m.Flags().N}, "directive", "%s takes no flags", name)
	}
	if body := m.Body(); body != nil && body.Syntax() != nil {
		b.errAt(Site{File: site.File, N: body.Syntax()}, "directive", "%s takes no body", name)
	}
	if m.Expr() != nil {
		b.errAt(Site{File: site.File, N: m.Expr().Syntax()}, "directive", "%s takes no value", name)
	}
	var entries []stringAt
	as := ""
	var asSite Site
	for _, a := range m.Args().Args() {
		switch a := a.(type) {
		case ast.PositionalArg:
			if e, ok := b.entry(site, name, a.Expr()); ok {
				entries = append(entries, e)
			}
		case ast.NamedArg:
			at := Site{File: site.File, N: a.N, Scope: sc}
			id := a.Ident()
			if id == nil || id.Text != "as" || name != "import" {
				arg := ""
				if id != nil {
					arg = id.Text
				}
				b.errAt(at, "unknown-argument", "%s takes no argument %s", name, arg)
				continue
			}
			pe, ok := a.Expr().(ast.PathExpr)
			segs := []string(nil)
			if ok {
				segs = PathSegs(pe.Path().N)
			}
			if len(segs) != 1 {
				b.errAt(at, "directive", "as takes a name, as in as = staff")
				continue
			}
			as, asSite = segs[0], at
		}
	}
	if as != "" && len(entries) != 1 {
		b.errAt(asSite, "directive", "an import with as takes exactly one entry")
		as = ""
	}
	b.act(site, name, entries, as, target, sc)
}

func (b *builder) act(site Site, name string, entries []stringAt, as string, target *Node, sc *Scope) {
	if name == "import" {
		b.imports(site, entries, as, sc)
	} else {
		b.includes(site, entries, target, sc)
	}
}

// entry reads one argument of a directive: a plain string literal.
func (b *builder) entry(site Site, name string, x ast.Expr) (stringAt, bool) {
	if x == nil {
		return stringAt{}, false
	}
	at := Site{File: site.File, N: x.Syntax(), Scope: site.Scope}
	s, ok := StringValue(x.Syntax())
	if !ok {
		if x.Syntax().Kind == syntax.StringLit {
			b.errAt(at, "type", "%s entries are plain strings, without interpolation", name)
		} else {
			b.errAt(at, "type", "expected String, got %s", x.Syntax().Text())
		}
		return stringAt{}, false
	}
	return stringAt{s, at}, true
}

// directivesAllowed reports whether a directive may stand in the body a
// scope reads, and reports it where it may not.
func (b *builder) directivesAllowed(site Site, name string, sc *Scope) bool {
	if sc.directives {
		return true
	}
	if fr := sc.InFragment(); fr != nil {
		b.errAt(site, "directive", "%s stands only in a file body, and the body of fragment %s isn't one, its fragment file included: write it where the fragment is declared", name, fr.Name)
		return false
	}
	b.errAt(site, "directive", "%s stands only in a file body: at a file's root, in a package's body or in a scoped body such as refunds.{ … }", name)
	return false
}

// oldDirective reads `import = […]` and `include = […]`, the form before
// directives were calls: accepted with a deprecation warning whose fix
// rewrites it into the call.
func (b *builder) oldDirective(site Site, name string, m ast.Set, target *Node, sc *Scope) {
	if !b.directivesAllowed(site, name, sc) {
		return
	}
	arr, ok := m.Expr().(ast.ArrayExpr)
	if !ok {
		b.errAt(site, "directive", "%s takes a list of strings; write it as %s(…)", name, name)
		return
	}
	d := diag.Diagnostic{Severity: diag.Warning, Code: "deprecated-directive", File: string(site.File.ID),
		Message: fmt.Sprintf("%s = […] is deprecated: write %s(…)", name, name)}
	d.Start, d.End = m.Path().N.Span()
	if lb, rb := arr.LBracket(), arr.RBracket(); lb != nil && rb != nil {
		start, _ := m.Path().N.Span()
		_, lbEnd := lb.Span()
		rs, re := rb.Span()
		d.Fixes = []diag.Fix{{Title: fmt.Sprintf("Write %s(…)", name), Edits: []diag.Edit{
			{File: string(site.File.ID), Start: start, End: lbEnd, New: name + "("},
			{File: string(site.File.ID), Start: rs, End: re, New: ")"},
		}}}
	}
	b.t.Diags.Add(d)
	var entries []stringAt
	for _, x := range arr.Exprs() {
		if e, ok := b.entry(site, name, x); ok {
			entries = append(entries, e)
		}
	}
	b.act(site, name, entries, "", target, sc)
}

// aliased is the node an import with `as` is visible under: the package
// node, as `doc` of std/doc, or the root of a package without one.
func (p *Package) aliased() *Node {
	if p.Node != nil {
		return p.Node
	}
	if p.Tree != nil {
		return p.Tree.Root
	}
	return nil
}
