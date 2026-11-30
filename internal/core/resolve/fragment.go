package resolve

import (
	"fmt"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// ShapeFragment marks a fragment's body as read at its declaration: a node
// outside its parent's children, checked as a body of each kind the
// fragment's `on` lists.
const ShapeFragment Shape = ShapeElement + 4

// Fragment is a fragment's body: a piece of tree, written as tree, that an
// invocation adds to the body that invokes it.
type Fragment struct {
	// Body holds the members as read at the declaration, where they're
	// checked once. Its parent is the fragment, but it isn't among the
	// fragment's children, so nothing that walks the tree reaches it.
	Body *Node
	// Members are the body's members as written: inline, or the top level
	// of the fragment file `source` names, in File.
	Members []ast.Member
	File    *File
	// Params is the scope of the parameters, `context` and what `expects`
	// lists; its parent is where the fragment is declared.
	Params *Scope
}

// FragmentUse is what a node an invocation of a fragment added stands for:
// the invocation, and the fragment it invokes.
type FragmentUse struct {
	Inv, Fragment *Node
}

// IsFragmentType reports whether a declaration's kind slot names
// std/schema's fragment, as `probes: fragment(on = [types.service])`.
func IsFragmentType(t ast.Type) bool {
	nt, ok := t.(ast.NamedType)
	if !ok {
		return false
	}
	switch PathText(nt.Path().N) {
	case "fragment", "schema.fragment":
		return true
	}
	return false
}

// InFragment returns the fragment whose body the scope is in, at its
// declaration or at an invocation, or nil.
func (s *Scope) InFragment() *Node {
	for sc := s; sc != nil; sc = sc.Parent {
		if sc.Fragment != nil {
			return sc.Fragment
		}
	}
	return nil
}

// IsExpects reports whether a member is a call of std/schema's expects.
func IsExpects(m ast.Member) bool {
	inv, ok := m.(ast.Invoke)
	if !ok || inv.N == nil {
		return false
	}
	switch PathText(inv.Path().N) {
	case "expects", "schema.expects":
		return true
	}
	return false
}

// ExpectsParams returns what an `expects(name: K, …)` call lists, each a
// name with the kind, type or fragment the member must be.
func ExpectsParams(n *syntax.Node) []ast.Param {
	for _, ch := range n.Children {
		if ch, ok := ch.(*syntax.Node); ok && ch.Kind == syntax.Params {
			return ast.Params{N: ch}.Params()
		}
	}
	return nil
}

// fragment reads a fragment's declaration: its body, inline or in the
// fragment file `source` names, into a node of its own, in a scope where
// the parameters, `context` and the expected members come before where the
// fragment is declared.
func (b *builder) fragment(f *File, n *Node, m ast.Declare, params *Scope, site Site) {
	fr := &Fragment{Params: params, File: f}
	n.Fragment = fr
	params.Fragment = n
	b.t.FragmentDecls = append(b.t.FragmentDecls, n)
	switch body := m.Body().(type) {
	case ast.StructBody:
		fr.Members = body.Members()
	case ast.ProseBlock:
		fr.Members = []ast.Member{body}
	default:
	}
	if src := b.fragmentSource(n, m.Type(), site); src != nil {
		if m.Body() != nil && m.Body().Syntax() != nil {
			b.errAt(Site{File: f, N: m.Body().Syntax()}, "fragment", "fragment %s takes a body or a source, not both", n.Name)
		} else {
			fr.File = src
			fr.Members = ast.File{N: src.Tree.Root}.Members()
		}
	}
	params.addLocal(&Local{Name: "context", Site: site, Param: true, Context: true, Offset: -1})
	for _, mem := range fr.Members {
		if !IsExpects(mem) {
			continue
		}
		for _, p := range ExpectsParams(mem.Syntax()) {
			if id := p.Ident(); id != nil {
				params.addLocal(&Local{Name: id.Text, Site: Site{File: fr.File, N: p.N, Scope: params}, Type: p.Type(), Param: true, Expect: true, Offset: -1})
			}
		}
	}
	body := &Node{Shape: ShapeFragment, Decl: site, Parent: n}
	fr.Body = body
	sc := &Scope{Parent: params, Node: body, File: fr.File, Fragment: n}
	body.Body = sc
	if fr.File != f {
		b.t.scopes[fr.File.ID] = sc
	}
	b.members(fr.File, fr.Members, body, sc)
}

// fragmentSource reads the fragment file a fragment's `source` names,
// relative to the declaring file, as `kinds(author: Ref(actor)):
// fragment(on = [section], source = "./kinds.fragment.heron")`. The file is
// the fragment's alone: it's never part of the tree.
func (b *builder) fragmentSource(n *Node, typ ast.Type, site Site) *File {
	t, ok := typ.(ast.NamedType)
	if !ok {
		return nil
	}
	for _, a := range t.Args().Args() {
		na, ok := a.(ast.NamedArg)
		if !ok || na.Ident() == nil || na.Ident().Text != "source" || na.Expr() == nil {
			continue
		}
		at := Site{File: site.File, N: na.Expr().Syntax(), Scope: site.Scope}
		n.SourceSite = at
		s, ok := StringValue(at.N)
		if !ok {
			b.errAt(at, "fragment-source", "the source of fragment %s is a plain string", n.Name)
			return nil
		}
		if !syntax.IsFragmentFile(s) {
			b.errAt(at, "fragment-source", "the source of fragment %s is a fragment file, whose name ends in %s", n.Name, syntax.FragmentSuffix)
			return nil
		}
		id, err := join(site.File.ID.Dir(), s)
		if err != nil {
			b.errAt(at, "fragment-source", "%v", err)
			return nil
		}
		f, err := b.r.Loader.Load(id)
		if err != nil {
			b.errAt(at, "fragment-source", "cannot read %s, the source of fragment %s: no such file", s, n.Name)
			return nil
		}
		n.Source = f
		b.t.Targets[at.N] = id
		for _, d := range f.Tree.Diags {
			b.t.Diags.Errorf(string(f.ID), d.Start, d.End, "syntax", "%s", d.Message)
		}
		for _, g := range b.t.Fragments {
			if g == f {
				b.errAt(at, "fragment-source", "%s is already the source of another fragment", s)
				return nil
			}
		}
		b.t.Fragments = append(b.t.Fragments, f)
		return f
	}
	return nil
}

// FragmentOf returns the fragment an invocation calls: the first binding
// of its callee that is one, wherever another binding of the name comes
// first, as `kinds(author)` inside a section named kinds does.
func FragmentOf(inv *Node) *Node {
	if inv.Decl.N == nil || inv.Decl.N.Kind != syntax.Invoke || inv.Decl.Scope == nil {
		return nil
	}
	p := ast.Invoke{N: inv.Decl.N}.Path().N
	segs := PathSegs(p)
	if len(segs) == 0 {
		return nil
	}
	at, _ := p.Span()
	var out *Node
	inv.Decl.Scope.Each(segs[0], inv.Decl.File, at, func(bd Binding) bool {
		n := bd.Node
		for _, s := range segs[1:] {
			if n == nil {
				break
			}
			n = n.Child(s)
		}
		for n != nil && n.Fragment == nil && n.Origin != nil {
			n = n.Origin
		}
		if n != nil && n.Fragment != nil {
			out = n
			return false
		}
		return true
	})
	return out
}

// expandFragment adds what a fragment declares to the body that invokes
// it, at the invocation's place: its members read again from the same
// syntax, copied, in a scope where each parameter is bound to its
// argument by value, `context` to the invoking node and each expected
// member to the node of that name, before where the fragment is declared.
// Nothing is printed or parsed again. What the copies get wrong that
// depends on the invocation, such as a member that collides, is reported at
// the invocation.
func (b *builder) expandFragment(inv, frag *Node) {
	fr := frag.Fragment
	target := inv.Parent
	isc, ifile := inv.Decl.Scope, inv.Decl.File
	sc := &Scope{Parent: fr.Params.Parent, Node: target, File: fr.File, Fragment: frag}
	var params []ast.Param
	if frag.Decl.N != nil && frag.Decl.N.Kind == syntax.Declare {
		params = ast.Declare{N: frag.Decl.N}.Params().Params()
	}
	args := map[string]ast.Expr{}
	argSites := map[string]*syntax.Node{}
	pos := 0
	for _, a := range (ast.Invoke{N: inv.Decl.N}).Args().Args() {
		switch a := a.(type) {
		case ast.NamedArg:
			if id := a.Ident(); id != nil && a.Expr() != nil {
				args[id.Text], argSites[id.Text] = a.Expr(), a.N
			}
		case ast.PositionalArg:
			if pos < len(params) {
				if id := params[pos].Ident(); id != nil && a.Expr() != nil {
					args[id.Text], argSites[id.Text] = a.Expr(), a.N
				}
			}
			pos++
		}
	}
	for _, p := range params {
		id := p.Ident()
		if id == nil {
			continue
		}
		l := &Local{Name: id.Text, Site: Site{File: frag.Decl.File, N: p.N, Scope: fr.Params}, Type: p.Type(), Param: true, Offset: -1}
		if e := args[id.Text]; e != nil {
			l.Value = e
			l.Site = Site{File: ifile, N: argSites[id.Text], Scope: isc}
			l.Bound = refOf(e, isc, ifile)
		} else if d := p.Default(); d != nil {
			l.Value = d
			l.Bound = refOf(d, fr.Params, frag.Decl.File)
		}
		sc.addLocal(l)
	}
	sc.addLocal(&Local{Name: "context", Site: inv.Decl, Bound: target, Context: true, Offset: -1})
	for name, l := range fr.Params.Locals {
		if !l.Expect {
			continue
		}
		cp := *l
		cp.Bound = target.Child(name)
		sc.addLocal(&cp)
	}
	use := &FragmentUse{Inv: inv, Fragment: frag}
	sc.Use = use
	before, prose, nd := len(target.Children), len(target.Prose), len(b.t.Diags)
	marks := map[*Node]bool{}
	for _, m := range fr.Members {
		if IsExpects(m) || m.Syntax() == nil {
			continue
		}
		cl := ast.AsMember(m.Syntax().Clone())
		if cl == nil {
			continue
		}
		b.member(fr.File, cl, target, sc)
	}
	for _, c := range target.Children[before:] {
		marks[c] = true
	}
	// Sets that amended a node the body had already are marked by their
	// site, which is in the fragment's file.
	for _, c := range target.Children[:before] {
		if c.ValueSite.Scope == sc {
			marks[c] = true
		}
	}
	for c := range marks {
		c.Use = use
	}
	// What it added takes the invocation's place: the nodes, and the
	// text among the node's own.
	added := append([]*Node(nil), target.Children[before:]...)
	kept := target.Children[:0:0]
	for _, c := range target.Children[:before] {
		if c == inv {
			kept = append(kept, added...)
			continue
		}
		kept = append(kept, c)
	}
	target.Children = kept
	b.t.Invocations = append(b.t.Invocations, inv)
	start, _ := inv.Decl.Span()
	if text := target.Prose[prose:]; len(text) > 0 {
		text = append([]Site(nil), text...)
		at := prose
		for i, p := range target.Prose[:prose] {
			if p.File == inv.Decl.File && p.N != nil {
				if s, _ := p.Span(); s > start {
					at = i
					break
				}
			}
		}
		rest := append([]Site(nil), target.Prose[at:prose]...)
		target.Prose = append(append(target.Prose[:at:at], text...), rest...)
	}
	// A problem reading the copies, such as a member that collides with
	// one the body declares, depends on the invocation: it's reported
	// there, with the fragment's line.
	b.t.Diags = remapToInvocation(b.t.Diags, nd, inv, frag)
}

// remapToInvocation moves the diagnostics from index from on that are in a
// fragment's files to the invocation, with where in the fragment they
// arose as related information.
func remapToInvocation(ds diag.List, from int, inv, frag *Node) diag.List {
	files := map[string]bool{}
	if frag.Decl.File != nil {
		files[string(frag.Decl.File.ID)] = true
	}
	if fr := frag.Fragment; fr != nil && fr.File != nil {
		files[string(fr.File.ID)] = true
	}
	for i := from; i < len(ds); i++ {
		d := ds[i]
		if !files[d.File] {
			continue
		}
		ds[i] = AtInvocation(d, inv, frag)
	}
	return ds
}

// AtInvocation reports a diagnostic that arose in a fragment's body at the
// invocation that added the body, with the place in the fragment as
// related information.
func AtInvocation(d diag.Diagnostic, inv, frag *Node) diag.Diagnostic {
	if inv.Decl.File == nil {
		return d
	}
	rel := diag.Related{File: d.File, Start: d.Start, End: d.End, Message: fmt.Sprintf("in fragment %s", frag.Name)}
	d.Related = append([]diag.Related{rel}, d.Related...)
	d.File = string(inv.Decl.File.ID)
	d.Start, d.End = inv.Decl.Span()
	if p := calleeSpan(inv.Decl); p != nil {
		d.Start, d.End = p[0], p[1]
	}
	d.Fixes = nil
	return d
}

// refOf returns the node an argument names, when it's a path that
// resolves from where it's written to a node.
func refOf(e ast.Expr, sc *Scope, file *File) *Node {
	pe, ok := e.(ast.PathExpr)
	if !ok || sc == nil {
		return nil
	}
	segs := PathSegs(pe.Path().N)
	if len(segs) == 0 {
		return nil
	}
	at, _ := pe.N.Span()
	var out *Node
	sc.Each(segs[0], file, at, func(bd Binding) bool {
		if bd.Local != nil {
			return false
		}
		n := bd.Node
		for _, s := range segs[1:] {
			if n == nil {
				break
			}
			n = n.Child(s)
		}
		if n != nil {
			out = n
			return false
		}
		return true
	})
	return out
}
