package types

import (
	"fmt"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// IsFragment reports whether a node declares a fragment.
func (c *Checker) IsFragment(n *resolve.Node) bool { return c.metaIs(n, "schema", "schema.fragment") }

// IsMacro reports whether a node declares a macro.
func (c *Checker) IsMacro(n *resolve.Node) bool { return IsStd(c.KindOf(n), "core", "core.macro") }

// isInvocable is what an invocation's callee wants first: a fragment or a
// macro.
func (c *Checker) isInvocable(n *resolve.Node) bool { return c.IsFragment(n) || c.IsMacro(n) }

// Invoked returns the fragment or macro an invocation in structure calls:
// the first binding of its callee that is one, wherever another binding
// of the name comes first, as a section named kinds does for
// `kinds(author)` inside it.
func (c *Checker) Invoked(n *resolve.Node) *resolve.Node {
	if n.Decl.N == nil || n.Decl.N.Kind != syntax.Invoke {
		return nil
	}
	p := calleePath(n)
	if p == nil {
		return nil
	}
	b := c.lookupWanted(n.Decl.Scope, n.Decl.File, off(p), resolve.PathSegs(p), c.isInvocable)
	if b.Node == nil || !c.isInvocable(b.Node) {
		return nil
	}
	return b.Node
}

// Fragment returns the fragment an invocation calls, or nil.
func (c *Checker) Fragment(n *resolve.Node) *resolve.Node {
	if d := c.Invoked(n); d != nil && c.IsFragment(d) {
		return d
	}
	return nil
}

// Expected is a member a fragment or macro expects the invoking node to
// have: its name, the kind, type or fragment it must be, and where
// `expects` lists it.
type Expected struct {
	Name string
	Type ast.Type
	Site resolve.Site
}

// Expects lists what a fragment or macro expects.
func (c *Checker) Expects(d *resolve.Node) []Expected {
	var calls []resolve.Site
	if fr := fragmentOf(d); fr != nil {
		for _, m := range fr.Members {
			if resolve.IsExpects(m) {
				calls = append(calls, resolve.Site{File: fr.File, N: m.Syntax(), Scope: fr.Params})
			}
		}
	} else {
		for _, ch := range d.Children {
			if ch.Decl.N != nil && ch.Decl.N.Kind == syntax.Invoke && resolve.IsExpects(ast.Invoke{N: ch.Decl.N}) {
				calls = append(calls, ch.Decl)
			}
		}
	}
	var out []Expected
	for _, s := range calls {
		for _, p := range resolve.ExpectsParams(s.N) {
			if id := p.Ident(); id != nil {
				out = append(out, Expected{Name: id.Text, Type: p.Type(), Site: resolve.Site{File: s.File, N: p.N, Scope: s.Scope}})
			}
		}
	}
	return out
}

// fragmentOf is a fragment declaration's body, through a mounted node.
func fragmentOf(d *resolve.Node) *resolve.Fragment {
	for x := d; x != nil; x = x.Origin {
		if x.Fragment != nil {
			return x.Fragment
		}
		if x.Origin == nil {
			break
		}
	}
	return nil
}

// bodyKinds are the kinds a body is a body of, for an invocation in it: a
// fragment's body at its declaration is a body of each kind its `on`
// lists, a file's root and a package's body are package bodies, and any
// other body is one of its node's kind.
func (c *Checker) bodyKinds(n *resolve.Node) []*resolve.Node {
	switch {
	case n == nil:
		return nil
	case n.Shape == resolve.ShapeFragment:
		return c.On(n.Parent)
	case n.Shape == resolve.ShapeRoot || n.Shape == resolve.ShapeScoped && c.metaOf(n).decl == nil:
		if p := c.packageKind(n); p != nil {
			return []*resolve.Node{p}
		}
		return nil
	}
	if k := c.KindOf(n); k != nil {
		return []*resolve.Node{k}
	}
	return nil
}

// packageKind is std/schema's package, as a scope sees it.
func (c *Checker) packageKind(n *resolve.Node) *resolve.Node {
	if c.pkgKind != nil {
		return c.pkgKind
	}
	seen := map[*resolve.Tree]bool{}
	var find func(t *resolve.Tree) *resolve.Node
	find = func(t *resolve.Tree) *resolve.Node {
		if t == nil || seen[t] {
			return nil
		}
		seen[t] = true
		for _, p := range t.Imports {
			if p.Name == "std/schema" {
				if k := p.Lookup("package"); k != nil {
					return k
				}
			}
			if k := find(p.Tree); k != nil {
				return k
			}
		}
		return nil
	}
	c.pkgKind = find(c.Tree)
	return c.pkgKind
}

// Placed reports whether an invocation of a fragment or macro stands in a
// body whose kind its `on` lists; a macro without `on` stands anywhere.
func (c *Checker) Placed(inv, d *resolve.Node) bool { return c.Lands(inv.Parent, d) }

// Lands reports whether a fragment or macro may be invoked in a body: the
// body's kind is one its `on` lists, as completion offers it.
func (c *Checker) Lands(body, d *resolve.Node) bool {
	on := c.On(d)
	if len(on) == 0 {
		return !c.IsFragment(d)
	}
	kinds := c.bodyKinds(body)
	if len(kinds) == 0 {
		return false
	}
	for _, k := range kinds {
		if !c.Fits(k, on) {
			return false
		}
	}
	return true
}

// Lacks returns the first member a macro expects that the invoking node
// doesn't have, with why, or "" when it has them all.
func (c *Checker) Lacks(inv, d *resolve.Node) string {
	if inFragmentBody(inv) {
		return ""
	}
	for _, e := range c.Expects(d) {
		if why := c.expectedMember(inv.Parent, e); why != "" {
			return why
		}
	}
	return ""
}

// inFragmentBody reports whether a node is inside a fragment's body as
// read at its declaration, where what an invocation stands in isn't known.
func inFragmentBody(n *resolve.Node) bool {
	for x := n.Parent; x != nil; x = x.Parent {
		if x.Shape == resolve.ShapeFragment {
			return true
		}
	}
	return false
}

func what(c *Checker, d *resolve.Node) string {
	if c.IsFragment(d) {
		return "fragment " + d.Name
	}
	return "macro " + d.Name
}

// invocation checks an invocation of a fragment or macro against what the
// invocation decides: the body it stands in, what it expects there, and
// its arguments. Each problem is reported at the invocation, with the
// fragment's or macro's line.
func (c *Checker) invocation(n, d *resolve.Node, args ast.Args, sc *resolve.Scope, file *resolve.File) {
	p := calleePath(n)
	report := func(code, msg string, rel ...diag.Related) {
		s, e := spanOf(p)
		dg := diag.Diagnostic{Severity: diag.Error, Code: code, File: string(file.ID), Start: s, End: e, Message: msg}
		dg.Related = append(rel, related(d.Decl, fmt.Sprintf("%s is declared here", what(c, d))))
		c.diags.Add(dg)
	}
	if !c.Placed(n, d) {
		var on []string
		for _, k := range c.On(d) {
			on = append(on, k.Name)
		}
		where := "this body"
		if ks := c.bodyKinds(n.Parent); len(ks) > 0 {
			var names []string
			for _, k := range ks {
				names = append(names, k.Name)
			}
			where = "a " + strings.Join(names, " or ") + " body"
		}
		switch {
		case len(on) == 0:
			report("fragment-on", fmt.Sprintf("%s has no on, so nothing may invoke it", what(c, d)))
		default:
			report("invocation", fmt.Sprintf("%s is invoked in %s, and its on lists %s", what(c, d), where, strings.Join(on, ", ")))
		}
	} else if !inFragmentBody(n) {
		for _, e := range c.Expects(d) {
			if why := c.expectedMember(n.Parent, e); why != "" {
				report("expects", why, related(e.Site, "expected here"))
			}
		}
	}
	if c.IsFragment(d) {
		params := c.Params(d)
		c.args(args, params, "fragment "+d.Name, sc, file, true)
		c.refArgs(d, args, params, sc, file)
		return
	}
	c.call(d, args, sc, file)
}

// refArgs reports an argument of a fragment's Ref(K) parameter that names
// a node of another kind: the argument fills the parameter as a reference,
// so it must be a K wherever the body uses it.
func (c *Checker) refArgs(d *resolve.Node, args ast.Args, params []Param, sc *resolve.Scope, file *resolve.File) {
	slots := c.ArgSlots(args, params, sc, file)
	for i, a := range args.Args() {
		var p *Param
		var x ast.Expr
		switch a := a.(type) {
		case ast.PositionalArg:
			if slots[i] >= 0 {
				p, x = &params[slots[i]], a.Expr()
			}
		case ast.NamedArg:
			if a.Ident() != nil {
				p, x = findParam(params, a.Ident().Text), a.Expr()
			}
		}
		if p == nil || x == nil || p.Type.decl == nil || !IsStd(p.Type.decl, "schema", "schema.Ref") {
			continue
		}
		k := c.refKind(p.Type)
		pe, ok := x.(ast.PathExpr)
		if k == nil || !ok || !c.IsKind(k) {
			continue
		}
		b := c.lookupBinding(sc, file, off(pe.N), resolve.PathSegs(pe.Path().N))
		if b.Node == nil {
			continue
		}
		got := c.KindOf(b.Node)
		if got != nil && (got == k || c.Fits(got, []*resolve.Node{k}) || c.IsKindOrExtends(got, k)) {
			continue
		}
		name := "no kind"
		if got != nil {
			name = article(got.Name)
		}
		c.errorf(file, x.Syntax(), "type", "fragment %s takes %s for %s, and %s is %s", d.Name, article(k.Name), p.Name, strings.TrimSpace(x.Syntax().Text()), name)
	}
}

// article puts "a" or "an" before a word.
func article(w string) string {
	if w != "" && strings.ContainsRune("aeiouAEIOU", rune(w[0])) {
		return "an " + w
	}
	return "a " + w
}

func related(s resolve.Site, msg string) diag.Related {
	start, end := s.Span()
	file := ""
	if s.File != nil {
		file = string(s.File.ID)
	}
	return diag.Related{File: file, Start: start, End: end, Message: msg}
}

// expectedMember says why a node lacks a member a fragment or macro
// expects, or "" when it has it: the member is a child, or the value of
// one of its kind's parameters, of the kind or type `expects` names, or
// with every member of the fragment it names.
func (c *Checker) expectedMember(ctx *resolve.Node, e Expected) string {
	where := qualified(ctx)
	if where == "" {
		where = "the root"
	}
	m := c.memberAt(ctx, e.Name)
	if m == nil {
		return fmt.Sprintf("%s has no %s, which it expects", where, e.Name)
	}
	nt, ok := e.Type.(ast.NamedType)
	if !ok {
		return ""
	}
	want := c.lookupPath(e.Site.Scope, e.Site.File, off(nt.N), resolve.PathSegs(nt.Path().N), func(x *resolve.Node) bool {
		return c.IsKind(x) || c.IsType(x) || c.IsFragment(x)
	})
	switch {
	case want == nil:
		return ""
	case c.IsFragment(want):
		return c.holds(m, want)
	case c.IsKind(want):
		if k := c.KindOf(m); k == nil || (k != want && !c.Fits(k, []*resolve.Node{want}) && !c.IsKindOrExtends(k, want)) {
			return fmt.Sprintf("%s.%s isn't %s, as it's expected to be", where, e.Name, article(want.Name))
		}
	case c.IsType(want):
		if t := c.TypeOf(m); t != want {
			return fmt.Sprintf("%s.%s isn't %s, as it's expected to be", where, e.Name, article(want.Name))
		}
	}
	return ""
}

// memberAt finds a member of a node by name: a child, or the node a
// parameter of its kind names.
func (c *Checker) memberAt(n *resolve.Node, name string) *resolve.Node {
	if ch := n.Child(name); ch != nil {
		return ch
	}
	k := c.KindOf(n)
	if k == nil || n.Decl.N == nil {
		return nil
	}
	var args ast.Args
	switch n.Decl.N.Kind {
	case syntax.Invoke:
		args = ast.Invoke{N: n.Decl.N}.Args()
	case syntax.Declare:
		if nt, ok := (ast.Declare{N: n.Decl.N}).Type().(ast.NamedType); ok {
			args = nt.Args()
		}
	}
	params := c.KindParams(k, n)
	slots := c.ArgSlots(args, params, n.Decl.Scope, n.Decl.File)
	for i, a := range args.Args() {
		var x ast.Expr
		var pname string
		switch a := a.(type) {
		case ast.PositionalArg:
			if slots[i] < 0 {
				continue
			}
			pname, x = params[slots[i]].Name, a.Expr()
		case ast.NamedArg:
			if a.Ident() == nil {
				continue
			}
			pname, x = a.Ident().Text, a.Expr()
		}
		if pname != name {
			continue
		}
		if pe, ok := x.(ast.PathExpr); ok {
			return c.lookupPath(n.Decl.Scope, n.Decl.File, off(pe.N), resolve.PathSegs(pe.Path().N), nil)
		}
	}
	return nil
}

// holds says why a node doesn't have every member a fragment declares,
// with the same kind and signature, however they got there, or "".
func (c *Checker) holds(n, frag *resolve.Node) string {
	fr := fragmentOf(frag)
	if fr == nil {
		return ""
	}
	for _, want := range fr.Body.Children {
		if want.Name == "" {
			continue
		}
		got := n.Child(want.Name)
		if got == nil {
			return fmt.Sprintf("%s has no %s, which fragment %s declares", qualified(n), want.Name, frag.Name)
		}
		if c.KindOf(got) != c.KindOf(want) || c.TypeOf(got) != c.TypeOf(want) || signature(got) != signature(want) {
			return fmt.Sprintf("%s.%s isn't what fragment %s declares", qualified(n), want.Name, frag.Name)
		}
	}
	return ""
}

// signature is a declaration's parameters and kind arguments as written,
// without layout.
func signature(n *resolve.Node) string {
	if n.Decl.N == nil {
		return ""
	}
	var b strings.Builder
	switch n.Decl.N.Kind {
	case syntax.Declare:
		d := ast.Declare{N: n.Decl.N}
		if d.Params().N != nil {
			b.WriteString(compact(d.Params().N))
		}
		if nt, ok := d.Type().(ast.NamedType); ok && nt.Args().N != nil {
			b.WriteString(compact(nt.Args().N))
		}
	case syntax.Invoke:
		if a := (ast.Invoke{N: n.Decl.N}).Args(); a.N != nil {
			b.WriteString(compact(a.N))
		}
	}
	return b.String()
}

func compact(n *syntax.Node) string {
	var b strings.Builder
	n.Tokens(func(t *syntax.Token) {
		if !t.Kind.IsTrivia() {
			b.WriteString(t.Text)
		}
	})
	return b.String()
}

// checkFragment checks a fragment's declaration: where it's declared, its
// parameters against the names around it, and that its body is tree, with
// no inserts and no code.
func (c *Checker) checkFragment(n *resolve.Node) {
	fr := n.Fragment
	if fr == nil {
		return
	}
	if p := n.Parent; p == nil || !(resolve.IsPackageNode(p) || c.IsPackage(p)) {
		c.errorf(n.Decl.File, pathNode(n.Decl.N), "fragment-outside-package", "fragment %s is declared outside a package: a fragment is declared only in a package body, or in a file a package body includes", n.Name)
	}
	if fr.File != nil && n.SourceSite.N == nil && len(fr.Members) == 0 && (ast.Declare{N: n.Decl.N}).Body() == nil {
		c.errorf(n.Decl.File, pathNode(n.Decl.N), "fragment", "fragment %s takes a body or a source", n.Name)
	}
	outer := fr.Params.Parent
	for _, p := range (ast.Declare{N: n.Decl.N}).Params().Params() {
		id := p.Ident()
		if id == nil {
			continue
		}
		if b := outer.Lookup(id.Text, nil, -1); b.Found() {
			at := "where the fragment is declared"
			if b.Node != nil && b.Node.Decl.File != nil {
				at = "by " + describe(c, b.Node)
			}
			c.diags.Errorf(string(n.Decl.File.ID), id.Start, id.End(), "shadow", "the parameter %s of fragment %s shadows the name %s, taken %s; rename the parameter", id.Text, n.Name, id.Text, at)
		}
		if id.Text == "context" {
			c.diags.Errorf(string(n.Decl.File.ID), id.Start, id.End(), "shadow", "the parameter context of fragment %s shadows the invoking node, context", n.Name)
		}
	}
	for _, m := range fr.Members {
		if m.Syntax() == nil {
			continue
		}
		m.Syntax().Walk(func(x *syntax.Node) bool {
			switch x.Kind {
			case syntax.Insert:
				c.errorf(fr.File, x, "fragment-insert", "a fragment has no ${…}: an argument is a whole value, reference or type; write a macro for source that varies")
				return false
			case syntax.DoBlock, syntax.Action:
				c.errorf(fr.File, x, "fragment-code", "a fragment has no code, no if, for or emit; write a macro for source that varies")
				return false
			}
			return true
		})
	}
}

// expectsCall checks an `expects(name: K, …)` call: it stands in a
// fragment or macro, and each K is a kind, a type or a fragment.
func (c *Checker) expectsCall(n *resolve.Node) {
	in := false
	for x := n.Parent; x != nil; x = x.Parent {
		if x.Shape == resolve.ShapeFragment || c.IsMacro(x) {
			in = true
			break
		}
	}
	if !in {
		c.errorf(n.Decl.File, calleePath(n), "expects", "expects stands only in a fragment or a macro")
	}
	for _, p := range resolve.ExpectsParams(n.Decl.N) {
		nt, ok := p.Type().(ast.NamedType)
		if !ok {
			continue
		}
		segs := resolve.PathSegs(nt.Path().N)
		x := c.lookupPath(n.Decl.Scope, n.Decl.File, off(nt.N), segs, func(x *resolve.Node) bool {
			return c.IsKind(x) || c.IsType(x) || c.IsFragment(x) || resolve.IsBuiltin(x)
		})
		if x == nil {
			c.errorf(n.Decl.File, nt.Path().N, "unresolved", "unknown kind, type or fragment %s%s", strings.Join(segs, "."), c.closest(n.Decl.Scope, segs[0]))
			continue
		}
		c.Refs[nt.Path().N] = x
		if !(c.IsKind(x) || c.IsType(x) || c.IsFragment(x) || resolve.IsBuiltin(x)) {
			c.errorf(n.Decl.File, nt.Path().N, "expects", "%s is not a kind, a type or a fragment", strings.Join(segs, "."))
		}
	}
}

// useDiags reports what checking the members an invocation added found:
// only what depends on the invocation. A problem the fragment's
// declaration has too, at the same place, is the declaration's, reported
// there; any other problem in the fragment's files is reported at the
// invocation, with the fragment's line.
func (c *Checker) useDiags(u *resolve.FragmentUse, ds diag.List) diag.List {
	if len(ds) == 0 {
		return ds
	}
	files := map[string]bool{}
	if u.Fragment.Decl.File != nil {
		files[string(u.Fragment.Decl.File.ID)] = true
	}
	fr := u.Fragment.Fragment
	if fr != nil && fr.File != nil {
		files[string(fr.File.ID)] = true
	}
	decl := c.declDiags(u.Fragment)
	out := ds[:0:0]
	for _, d := range ds {
		if !files[d.File] {
			out = append(out, d)
			continue
		}
		if decl[diagKey(d)] {
			continue
		}
		out = append(out, resolve.AtInvocation(d, u.Inv, u.Fragment))
	}
	return out
}

// siteUseDiags reports what checking a site an invocation of a fragment
// added found, as useDiags does, through every level of invocation.
// It stops at an invocation that added n itself, or a node n is in, which
// walking n reports.
func (c *Checker) siteUseDiags(n *resolve.Node, s resolve.Site, ds diag.List) diag.List {
	for i := 0; i < 64; i++ {
		u := s.Use()
		if u == nil || inUse(n, u) {
			break
		}
		ds = c.useDiags(u, ds)
		s = u.Inv.Decl
	}
	return ds
}

// inUse reports whether a node, or one it's in, is one an invocation
// added.
func inUse(n *resolve.Node, u *resolve.FragmentUse) bool {
	for x := n; x != nil; x = x.Parent {
		if x.Use == u {
			return true
		}
	}
	return false
}

func diagKey(d diag.Diagnostic) string {
	return fmt.Sprintf("%s:%d:%d:%s", d.File, d.Start, d.End, d.Code)
}

// declDiags are the problems a fragment's declaration has, checked in the
// tree that declares it, once per checker.
func (c *Checker) declDiags(frag *resolve.Node) map[string]bool {
	if c.fragDiags == nil {
		c.fragDiags = map[*resolve.Node]map[string]bool{}
	}
	if m, ok := c.fragDiags[frag]; ok {
		return m
	}
	m := map[string]bool{}
	c.fragDiags[frag] = m
	root := frag
	for root.Parent != nil {
		root = root.Parent
	}
	ck := c
	if root != c.Tree.Root && root.Package != nil && root.Package.Tree != nil {
		ck = New(root.Package.Tree)
	}
	var ds diag.List
	if ck == c {
		saved := c.diags
		c.diags = nil
		c.walk(frag)
		ds = c.diags
		c.diags = saved
	} else {
		ds = ck.CheckNode(frag)
	}
	for _, d := range ds {
		m[diagKey(d)] = true
	}
	return m
}
