package types

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// Checker type-checks one resolved tree. Its queries, such as Meta, Field
// and KindOf, are what lints and the language server read.
type Checker struct {
	Tree *resolve.Tree
	// annotated is the node whose annotations are being checked.
	annotated *resolve.Node
	diags     diag.List
	metas     map[*resolve.Node]*meta

	aliasBusy map[*resolve.Node]bool
	fieldBusy map[*resolve.Node]bool
	accepts   map[*resolve.Node][]acceptEntry
	// strict is set while overloads are tried: a path that names a node
	// doesn't pass for a scalar there.
	strict bool

	// LocalUses counts the references to each local and parameter.
	LocalUses map[*resolve.Local]int
	// Refs maps each path that resolved to the node it names, for
	// go-to-definition and the lints that follow references.
	Refs map[*syntax.Node]*resolve.Node
	// FlagRefs maps each flag written to the flag it resolved to.
	FlagRefs map[*syntax.Token]*resolve.Node
	// linkIdx indexes the nodes a link reaches by suffix, once built.
	linkIdx *linkIndex
	// errKids indexes each error's children, once built.
	errKids map[*resolve.Node][]*resolve.Node
	// variants caches each union's variants.
	variants map[*resolve.Node][]UnionVariant
	// fragDiags caches the problems of each fragment's declaration.
	fragDiags map[*resolve.Node]map[string]bool
	// pkgKind is std/schema's package, once found.
	pkgKind *resolve.Node
}

// New returns a checker for a tree.
func New(t *resolve.Tree) *Checker {
	return &Checker{
		Tree:      t,
		metas:     map[*resolve.Node]*meta{},
		aliasBusy: map[*resolve.Node]bool{},
		fieldBusy: map[*resolve.Node]bool{},
		accepts:   map[*resolve.Node][]acceptEntry{},
		LocalUses: map[*resolve.Local]int{},
		Refs:      map[*syntax.Node]*resolve.Node{},
		FlagRefs:  map[*syntax.Token]*resolve.Node{},
		variants:  map[*resolve.Node][]UnionVariant{},
	}
}

// Check checks every node of the tree and returns the diagnostics.
func Check(t *resolve.Tree) (*Checker, diag.List) {
	c := New(t)
	var out diag.List
	for _, n := range t.Root.Children {
		out = append(out, c.CheckNode(n)...)
	}
	out = append(out, c.CheckNode(t.Root)...)
	return c, out
}

// CheckNode checks a node and its descendants; the root alone is checked
// without its children. Results depend only on the node's sites and the
// tree's declarations, so callers may memoize them per node.
func (c *Checker) CheckNode(n *resolve.Node) diag.List {
	saved := c.diags
	c.diags = nil
	if n.Shape == resolve.ShapeRoot {
		c.own(n)
	} else {
		c.walk(n)
	}
	out := c.diags
	c.diags = saved
	return out
}

func (c *Checker) walk(n *resolve.Node) {
	if n.Use != nil {
		// A member an invocation of a fragment added: only what depends
		// on the invocation is reported, and at the invocation.
		saved := c.diags
		c.diags = nil
		c.walkNode(n)
		ds := c.useDiags(n.Use, c.diags)
		c.diags = append(saved, ds...)
		return
	}
	c.walkNode(n)
}

func (c *Checker) walkNode(n *resolve.Node) {
	c.own(n)
	for _, ch := range n.Children {
		c.walk(ch)
	}
	if n.Fragment != nil && n.Fragment.Body != nil {
		// A fragment's body is checked once, where it's declared.
		c.walk(n.Fragment.Body)
	}
}

func (c *Checker) errorf(file *resolve.File, at *syntax.Node, code, format string, args ...any) {
	if file == nil {
		return
	}
	s, e := spanOf(at)
	c.diags.Errorf(string(file.ID), s, e, code, format, args...)
}

// own checks what a node's own sites say: its kind slot, arguments, flags,
// annotations, value, prose and code.
func (c *Checker) own(n *resolve.Node) {
	if n.Shape == resolve.ShapeMounted && n.Decl.N != nil && n.Origin != nil && n.Decl.N == n.Origin.Decl.N {
		// Checked in its package; only amends made here are checked here.
		c.sites(n, false)
		return
	}
	switch n.Shape {
	case resolve.ShapeDeclared, resolve.ShapeValue:
		c.declared(n)
		switch {
		case c.IsError(n):
			c.checkError(n)
		case c.metaIs(n, "types", "types.union"):
			c.checkUnion(n)
		case c.IsEnum(n):
			c.checkConstants(n)
		case IsStd(c.KindOf(n), "core", "core.macro"):
			c.checkMacro(n)
		case n.Fragment != nil:
			c.checkFragment(n)
		}
	case resolve.ShapeAnon:
		c.anon(n)
	case resolve.ShapeSet:
		c.setValue(n)
	case resolve.ShapeImplicit:
		if n.Entered && n.Parent != nil && !c.Open(n.Parent) {
			if _, ok := c.Field(n.Parent, n.Name); !ok {
				c.errorf(n.Decl.File, pathNode(n.Decl.N), "unresolved",
					"%s doesn't exist, and entering never creates a node%s", qualified(n), c.closestField(n.Parent, n.Name))
			}
		}
	case resolve.ShapeElement:
		c.element(n)
	case resolve.ShapeHeading:
		if c.metaOf(n).decl == nil {
			c.errorf(n.Decl.File, n.Decl.N, "unresolved", "a heading needs a kind with heading = true in scope, such as section from std/doc")
		}
	}
	c.bodyContent(n)
	c.insteadStrength(n)
	c.sites(n, true)
}

// snakeName is a value name of an enum written as texts.
var snakeName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// checkConstants holds an enum written with arguments to its rules: a text
// of the names-alone form is a name in snake_case, names and constants are
// unique, every constant has one type, all texts or all integers, and the
// enum has no body.
func (c *Checker) checkConstants(n *resolve.Node) {
	k := c.KindOf(n)
	if k == nil || findParam(c.Params(k), "values") == nil {
		return
	}
	file := n.Decl.File
	names := map[string]bool{}
	consts := map[string]bool{}
	kind := ""
	for _, a := range declArgs(n) {
		var name string
		var at *syntax.Node
		var val ast.Expr
		switch a := a.(type) {
		case ast.PositionalArg:
			val, at = a.Expr(), a.N
			if v, ok := resolve.StringValue(val.Syntax()); ok {
				name = v
				if !snakeName.MatchString(v) {
					c.errorf(file, at, "enum", "%q isn't a name in snake_case: write it as name = %q", v, v)
				}
			}
		case ast.NamedArg:
			if a.Ident() == nil {
				continue
			}
			name, at, val = a.Ident().Text, a.N, a.Expr()
		}
		if val == nil {
			continue
		}
		if name != "" {
			if names[name] {
				c.errorf(file, at, "enum", "%s names two values of %s", name, n.Name)
			}
			names[name] = true
		}
		lit := literalKind(val)
		switch lit {
		case "a string", "a number":
		default:
			c.errorf(file, val.Syntax(), "enum", "a value of %s stands for a text or an integer, not %s", n.Name, orValue(lit))
			continue
		}
		if l, ok := val.(ast.Literal); ok && l.Number() != nil && strings.ContainsAny(l.Number().Text, ".eE") && !strings.HasPrefix(l.Number().Text, "0x") {
			c.errorf(file, val.Syntax(), "enum", "a value of %s stands for a text or an integer, not %s", n.Name, l.Number().Text)
			continue
		}
		if kind == "" {
			kind = lit
		} else if kind != lit {
			c.errorf(file, val.Syntax(), "enum", "the values of %s stand for %ss, and this one for %s", n.Name, strings.TrimPrefix(kind, "a "), lit)
		}
		text := strings.TrimSpace(val.Syntax().Text())
		if v, ok := resolve.StringValue(val.Syntax()); ok {
			text = strconv.Quote(v)
		}
		if _, positional := a.(ast.PositionalArg); consts[text] && !positional {
			c.errorf(file, val.Syntax(), "enum", "two values of %s stand for %s", n.Name, text)
		}
		consts[text] = true
	}
	for _, ch := range n.Children {
		if ch.Shape != resolve.ShapeConstant && ch.Decl.File != nil {
			c.errorf(ch.Decl.File, pathNode(ch.Decl.N), "enum", "%s takes its values as arguments, so it has no body", n.Name)
			break
		}
	}
}

func orValue(lit string) string {
	if lit == "" {
		return "a value"
	}
	return lit
}

// checkMacro reports a macro without exactly one of the forms its source
// is given in: a `source` file, an `=` template or a `do` body.
func (c *Checker) checkMacro(n *resolve.Node) {
	forms := 0
	for _, has := range []bool{n.SourceSite.N != nil, n.Shape == resolve.ShapeValue && n.Value != nil, len(n.Code) > 0} {
		if has {
			forms++
		}
	}
	if forms != 1 {
		c.errorf(n.Decl.File, pathNode(n.Decl.N), "macro", "macro %s takes exactly one of a source, a template and a do body", n.Name)
	}
}

// insteadStrength reports std/spec's `instead` outside a negative strength:
// the Specifications tab says it stands only under `must_not` or
// `should_not`, as the outcome a decider expects.
func (c *Checker) insteadStrength(n *resolve.Node) {
	var instead, positive *resolve.Node
	for _, ch := range n.Children {
		k := c.KindOf(ch)
		switch {
		case k == nil:
		case IsStd(k, "spec", "spec.instead"):
			if instead == nil {
				instead = ch
			}
		case IsStd(k, "spec", "spec.must_not"), IsStd(k, "spec", "spec.should_not"):
			return
		case IsStd(k, "spec", "spec.must"), IsStd(k, "spec", "spec.should"), IsStd(k, "spec", "spec.may"):
			positive = k
		}
	}
	if instead == nil || instead.Decl.File == nil {
		return
	}
	if positive != nil {
		c.errorf(instead.Decl.File, pathNode(instead.Decl.N), "instead", "instead stands only under a negative strength, and %s is positive", positive.Name)
		return
	}
	c.errorf(instead.Decl.File, pathNode(instead.Decl.N), "instead", "instead stands only under a negative strength, must_not or should_not")
}

// bodyContent checks a body against what its kind accepts: prose, code,
// and child kinds directly or through categories, each up to its max.
func (c *Checker) bodyContent(n *resolve.Node) {
	if n.Shape == resolve.ShapeFragment {
		// A body of each kind the fragment's on lists.
		for _, k := range c.On(n.Parent) {
			if c.IsKind(k) && !IsStd(k, "schema", "schema.package") {
				c.bodyContentAs(n, k)
			}
		}
		return
	}
	k := c.bodyKind(n)
	if k == nil || c.IsPackage(n) || n.Decl.File == nil {
		return
	}
	c.bodyContentAs(n, k)
}

func (c *Checker) bodyContentAs(n, k *resolve.Node) {
	at := n.Decl
	if n.Shape == resolve.ShapeFragment && n.Parent.Fragment != nil {
		at = n.Parent.SourceSite
		if at.N == nil {
			at = n.Parent.Decl
		}
	}
	prose := len(n.Prose) > 0
	if n.Shape == resolve.ShapeValue {
		switch n.Value.(type) {
		case ast.ProseLines, ast.ProseBlock:
			prose = true
		default:
		}
	}
	if prose && !c.acceptsMode(k, "prose") {
		c.errorf(at.File, pathNode(at.N), "accept", "%s takes no prose", k.Name)
	}
	if len(n.Code) > 0 && !c.acceptsMode(k, "code") {
		c.errorf(at.File, pathNode(at.N), "accept", "%s takes no do block", k.Name)
	}
	counts := map[*acceptEntry]int{}
	list := c.acceptList(k)
	for _, ch := range n.Children {
		if ch.Shape != resolve.ShapeAnon && ch.Shape != resolve.ShapeDeclared && ch.Shape != resolve.ShapeHeading && ch.Shape != resolve.ShapeElement {
			continue
		}
		x := c.KindOf(ch)
		if x == nil || c.isMemberKind(x) || IsStd(x, "schema", "schema.expects") {
			continue
		}
		if ch.Name != "" {
			if f, ok := c.Field(n, ch.Name); ok && !f.Open {
				continue
			}
		}
		var hit *acceptEntry
		for i := range list {
			a := &list[i]
			if a.bindingText != "" {
				continue // an entry's value, never a child
			}
			if a.kind == x || (a.category != nil && c.Fits(x, []*resolve.Node{a.category})) {
				hit = a
				break
			}
		}
		if hit == nil {
			c.errorf(ch.Decl.File, pathNode(ch.Decl.N), "accept", "%s doesn't accept %s%s", k.Name, x.Name, c.acceptHint(list))
			continue
		}
		counts[hit]++
		if hit.max > 0 && counts[hit] == hit.max+1 {
			what := x.Name
			if hit.category != nil {
				// A bound on a category counts all its kinds together.
				what = hit.category.Name + " node"
				if hit.max != 1 {
					what += "s"
				}
			}
			c.errorf(ch.Decl.File, pathNode(ch.Decl.N), "accept", "%s accepts at most %d %s", k.Name, hit.max, what)
		}
	}
}

func (c *Checker) acceptHint(list []acceptEntry) string {
	var names []string
	for _, a := range list {
		switch {
		case a.kind != nil:
			names = append(names, a.kind.Name)
		case a.category != nil:
			names = append(names, a.category.Name)
		}
	}
	if len(names) == 0 {
		return "; it accepts no child kinds"
	}
	return "; it accepts " + strings.Join(names, ", ")
}

func qualified(n *resolve.Node) string {
	if p := n.Path(); p != "" {
		return p
	}
	return n.Name
}

func pathNode(n *syntax.Node) *syntax.Node {
	if p := childOf(n, syntax.Path); p != nil {
		return p
	}
	return n
}

func childOf(n *syntax.Node, k syntax.Kind) *syntax.Node {
	if n == nil {
		return nil
	}
	for _, ch := range n.Children {
		if ch, ok := ch.(*syntax.Node); ok && ch.Kind == k {
			return ch
		}
	}
	return nil
}

// sites checks annotations, docs, prose and code from every site.
func (c *Checker) sites(n *resolve.Node, annotations bool) {
	if annotations {
		c.annotated = n
		for _, a := range n.Annotations {
			c.annotation(a)
		}
		c.annotated = nil
		for _, a := range n.GroupAnnotations {
			c.annotation(a)
		}
		for _, d := range n.Docs {
			c.prose(d.N, d.Scope, d.File)
		}
	}
	for _, p := range n.Prose {
		sc := p.Scope
		if n.Body != nil {
			sc = n.Body
		}
		if u := p.Use(); u != nil && !inUse(n, u) {
			// Text an invocation of a fragment added reads its names where
			// the fragment is declared, and only what depends on the
			// invocation is reported, there.
			saved := c.diags
			c.diags = nil
			c.prose(p.N, p.Scope, p.File)
			c.diags = append(saved, c.siteUseDiags(n, p, c.diags)...)
			continue
		}
		if n.Shape == resolve.ShapeElement && p.N == n.Decl.N {
			// An element's own text: its content, its nested elements aside.
			c.proseChildren(p.N, sc, p.File)
			continue
		}
		c.prose(p.N, sc, p.File)
	}
	for _, cd := range n.Code {
		sc := cd.Scope
		if n.Body != nil {
			sc = n.Body
		}
		c.code(cd.N, sc, cd.File)
	}
}

// --- declarations ---

func (c *Checker) declared(n *resolve.Node) {
	d := n.Decl
	var tt ast.Type
	var params ast.Params
	if d.N.Kind == syntax.Declare {
		dn := ast.Declare{N: d.N}
		tt, params = dn.Type(), dn.Params()
	} else {
		vn := ast.Value{N: d.N}
		tt, params = vn.Type(), vn.Params()
	}
	c.nameFlags(n)
	defer c.flagGroups(declNodeFlags(n), d.File)
	c.params(params, n.Body, d.File)
	if c.IsKind(n) || c.IsAnnotation(n) {
		c.paramOrder(n)
	}
	m := c.metaOf(n)
	nt, isNamed := tt.(ast.NamedType)
	if !isNamed {
		c.typeNames(tt, d.Scope, d.File)
	} else {
		sc := d.Scope
		if IsStd(m.decl, "apis", "apis.format") && n.Body != nil {
			// A format's roots may be types its body declares.
			sc = n.Body
		}
		c.slot(n, nt, m.decl, sc, d.File)
	}
	if n.Shape == resolve.ShapeValue && n.Value != nil {
		sc := n.Body
		if sc == nil {
			sc = d.Scope
		}
		if m.decl != nil && c.IsKind(m.decl) {
			// `name: kind = value` gives a kind instance its text, as in
			// `tour_term: term =| …`, or binds a func to its body.
			c.expr(n.Value, sc, d.File, nil)
		} else {
			c.value(n.Value, m.t, sc, d.File, nil)
		}
	}
}

// slot checks a `:` slot: the name resolves to a kind or a type, and its
// flags and arguments fit.
func (c *Checker) slot(n *resolve.Node, nt ast.NamedType, decl *resolve.Node, sc *resolve.Scope, file *resolve.File) {
	segs := resolve.PathSegs(nt.Path().N)
	b := c.lookupSlot(sc, file, off(nt.N), segs)
	switch {
	case b.Local != nil:
		c.LocalUses[b.Local]++
		c.typeArgs(nt.Args(), nil, sc, file)
		return
	case b.Node == nil:
		c.errorf(file, nt.Path().N, "unresolved", "unknown kind or type %s%s", strings.Join(segs, "."), c.closest(sc, segs[0]))
		return
	}
	c.Refs[nt.Path().N] = b.Node
	if decl == nil {
		decl = b.Node
	} else if c.IsKind(decl) && decl != b.Node && len(b.Node.Overloads) == 0 && decl.Name == b.Node.Name {
		// The enclosing kind's choice among kinds of one name.
		c.Refs[nt.Path().N] = decl
	}
	switch {
	case c.IsKind(decl):
		decl = c.pick(decl, nt.Args(), n, sc, file)
		c.kindFlags(nt.Flags(), decl, sc, file)
		c.args(nt.Args(), c.KindParams(decl, n), "kind "+decl.Name, sc, file, true)
	case c.IsType(decl):
		c.kindFlags(nt.Flags(), nil, sc, file)
		c.typeArgs(nt.Args(), decl, sc, file)
	default:
		c.errorf(file, nt.Path().N, "not-a-kind", "%s is not a kind or a type", strings.Join(segs, "."))
	}
}

func (c *Checker) nameFlags(n *resolve.Node) {
	fl := childOf(n.Decl.N, syntax.Flags)
	if fl == nil {
		return
	}
	k := c.EffectiveKind(n)
	for _, t := range (ast.Flags{N: fl}).Idents() {
		c.flag(t, k, n.Decl.Scope, n.Decl.File)
	}
}

func (c *Checker) kindFlags(fl ast.Flags, kind *resolve.Node, sc *resolve.Scope, file *resolve.File) {
	for _, t := range fl.Idents() {
		c.flag(t, kind, sc, file)
	}
}

// flag checks that a flag written on a node of kind k, or on an
// annotation, names a flag that attaches there, as ResolveFlag finds it.
func (c *Checker) flag(t *syntax.Token, k *resolve.Node, sc *resolve.Scope, file *resolve.File) {
	n, forms := c.ResolveFlag(t.Text, k, sc, file, t.Start)
	if len(forms) > 1 {
		c.diags.Errorf(string(file.ID), t.Start, t.End(), "ambiguous", "<%s> is declared for %s by more than one imported package: write %s", t.Text, k.Name, strings.Join(forms, " or "))
	}
	if n != nil {
		c.FlagRefs[t] = n
		return
	}
	if x := c.lookupPath(sc, file, t.Start, strings.Split(t.Text, "."), nil); x != nil && !c.IsFlag(x) && len(c.FlagsNamed(sc, t.Text)) == 0 {
		c.diags.Errorf(string(file.ID), t.Start, t.End(), "not-a-flag", "%s is not a flag", t.Text)
		return
	}
	c.diags.Errorf(string(file.ID), t.Start, t.End(), "unresolved", "unknown flag %s%s", t.Text, c.flagSuggestion(t.Text, k, sc))
}

// flagGroups reports a second flag of a group among the flags one node or
// annotation carries, once each flag has resolved: the flags of a group are
// alternatives, as `<tab>` and `<menu>` are the placement of an area.
func (c *Checker) flagGroups(toks []*syntax.Token, file *resolve.File) {
	type first struct {
		flag *resolve.Node
		text string
	}
	seen := map[string]first{}
	for _, t := range toks {
		f := c.FlagRefs[t]
		if f == nil {
			continue
		}
		g, ok := resolve.StringValue(namedArgSyntax(f, "group"))
		if !ok || g == "" {
			continue
		}
		old, dup := seen[g]
		switch {
		case !dup:
			seen[g] = first{f, t.Text}
		case old.flag != f:
			c.diags.Errorf(string(file.ID), t.Start, t.End(), "flag-group", "<%s> and <%s> are both in the group %s; a node carries one of them", old.text, t.Text, g)
		}
	}
}

// declNodeFlags are the flags a declaration carries: on its name, and on
// its kind slot.
func declNodeFlags(n *resolve.Node) []*syntax.Token {
	var toks []*syntax.Token
	if fl := childOf(n.Decl.N, syntax.Flags); fl != nil {
		toks = append(toks, (ast.Flags{N: fl}).Idents()...)
	}
	return append(toks, declFlags(n)...)
}

// flagSuggestion is what an unknown flag is reported with: where the flags
// of its name attach, or the closest flag that attaches to the kind.
func (c *Checker) flagSuggestion(name string, k *resolve.Node, sc *resolve.Scope) string {
	segs := strings.Split(name, ".")
	if others := c.FlagsNamed(sc, segs[len(segs)-1]); len(others) > 0 && k != nil {
		var on []string
		for _, f := range others {
			for _, x := range c.On(f) {
				on = append(on, x.Name)
			}
		}
		return fmt.Sprintf(" for %s; <%s> attaches to %s", k.Name, segs[len(segs)-1], strings.Join(on, ", "))
	}
	return c.closestWhere(sc, name, func(n *resolve.Node) bool {
		if !c.IsFlag(n) {
			return false
		}
		on := c.On(n)
		return k == nil || len(on) == 0 || c.Fits(k, on)
	})
}

// params checks parameter types, defaults and annotations.
func (c *Checker) params(ps ast.Params, sc *resolve.Scope, file *resolve.File) {
	for _, p := range ps.Params() {
		for _, f := range p.Flags().Idents() {
			c.flag(f, nil, sc, file)
		}
		c.flagGroups(p.Flags().Idents(), file)
		for _, a := range childrenOf(p.N, syntax.Annotation) {
			c.annotation(resolve.Site{File: file, N: a, Scope: sc})
		}
		if t := p.Type(); t != nil {
			c.typeNames(t, sc, file)
			if d := p.Default(); d != nil {
				c.value(d, c.typeOf(t, sc, file), sc, file, nil)
			}
		}
	}
}

func childrenOf(n *syntax.Node, k syntax.Kind) []*syntax.Node {
	var out []*syntax.Node
	for _, ch := range n.Children {
		if ch, ok := ch.(*syntax.Node); ok && ch.Kind == k {
			out = append(out, ch)
		}
	}
	return out
}

// typeNames checks that every name in a type resolves to a type.
func (c *Checker) typeNames(t ast.Type, sc *resolve.Scope, file *resolve.File) {
	switch t := t.(type) {
	case ast.NamedType:
		segs := resolve.PathSegs(t.Path().N)
		b := c.lookupSlot(sc, file, off(t.N), segs)
		switch {
		case b.Local != nil:
			c.LocalUses[b.Local]++
		case b.Node == nil:
			c.errorf(file, t.Path().N, "unresolved", "unknown type %s%s", strings.Join(segs, "."), c.closest(sc, segs[0]))
			return
		default:
			c.Refs[t.Path().N] = b.Node
		}
		c.typeArgs(t.Args(), b.Node, sc, file)
	case ast.OptionalType:
		c.typeNames(t.Type(), sc, file)
	case ast.UnionType:
		c.typeNames(t.Lhs(), sc, file)
		c.typeNames(t.Rhs(), sc, file)
	case ast.IntersectionType:
		c.typeNames(t.Lhs(), sc, file)
		c.typeNames(t.Rhs(), sc, file)
	default:
	}
}

// typeArgs checks a type's arguments: positional ones are types, named
// ones fill its parameters.
func (c *Checker) typeArgs(args ast.Args, decl *resolve.Node, sc *resolve.Scope, file *resolve.File) {
	if args.N == nil {
		return
	}
	var params []Param
	if decl != nil && !resolve.IsBuiltin(decl) {
		params = c.Params(decl)
	}
	for _, a := range args.Args() {
		switch a := a.(type) {
		case ast.PositionalArg:
			c.expr(a.Expr(), sc, file, nil)
			c.typeArgRef(a.Expr(), sc, file)
		case ast.NamedArg:
			if params != nil && a.Ident() != nil && findParam(params, a.Ident().Text) == nil {
				c.errorf(file, a.N, "unknown-argument", "%s takes no argument %s%s", decl.Name, a.Ident().Text, closestParam(params, a.Ident().Text))
			}
			c.expr(a.Expr(), sc, file, nil)
		}
	}
}

// typeArgRef records what a positional type argument names, as List(T)'s
// T or Ref(K)'s K: a kind or a type, wherever another binding of the name
// comes first.
func (c *Checker) typeArgRef(e ast.Expr, sc *resolve.Scope, file *resolve.File) {
	var p ast.PathExpr
	switch e := e.(type) {
	case ast.PathExpr:
		p = e
	case ast.CallExpr:
		callee, ok := e.Callee().(ast.PathExpr)
		if !ok {
			return
		}
		p = callee
		for _, a := range e.Args().Args() {
			if pa, ok := a.(ast.PositionalArg); ok {
				c.typeArgRef(pa.Expr(), sc, file)
			}
		}
	default:
		return
	}
	if b := c.lookupSlot(sc, file, off(p.N), resolve.PathSegs(p.Path().N)); b.Node != nil {
		c.Refs[p.Path().N] = b.Node
	}
}

func findParam(ps []Param, name string) *Param {
	for i := range ps {
		if ps[i].Name == name {
			return &ps[i]
		}
	}
	return nil
}

// ArgSlots maps each argument to the index of the parameter it fills, or
// -1 for none. A named argument fills its parameter; positional ones fill,
// in order, the parameters no argument names, and a variadic parameter
// takes the rest. An optional parameter that isn't a reference is passed
// over by a positional argument whose path names no type, where a variadic
// reference parameter follows it: `op(Order, place_order.3)` returns an
// Order and references the step, and `op(place_order.3)` only references
// it.
func (c *Checker) ArgSlots(args ast.Args, params []Param, sc *resolve.Scope, file *resolve.File) []int {
	return c.argSlots(args.Args(), params, sc, file)
}

// namedVariadic is the index of a variadic parameter flagged <named>,
// which also takes the named arguments no other parameter takes, or -1.
func namedVariadic(params []Param) int {
	for i, p := range params {
		if p.Variadic && p.Named {
			return i
		}
	}
	return -1
}

func (c *Checker) argSlots(list []ast.Arg, params []Param, sc *resolve.Scope, file *resolve.File) []int {
	named := map[string]bool{}
	for _, a := range list {
		if na, ok := a.(ast.NamedArg); ok && na.Ident() != nil {
			named[na.Ident().Text] = true
		}
	}
	refsAfter := func(i int) bool {
		for _, p := range params[i+1:] {
			if p.Variadic && c.refParam(p.Type) {
				return true
			}
		}
		return false
	}
	var out []int
	pos := 0
	nv := namedVariadic(params)
	for _, a := range list {
		switch a := a.(type) {
		case ast.NamedArg:
			slot := -1
			if a.Ident() != nil {
				for i := range params {
					if params[i].Name == a.Ident().Text {
						slot = i
					}
				}
			}
			if slot < 0 {
				slot = nv
			}
			out = append(out, slot)
		case ast.PositionalArg:
			for pos < len(params) && !params[pos].Variadic {
				p := params[pos]
				if named[p.Name] || (p.Optional && !c.refParam(p.Type) && refsAfter(pos) && !c.namesType(a.Expr(), sc, file)) {
					pos++
					continue
				}
				break
			}
			if pos >= len(params) {
				out = append(out, -1)
				continue
			}
			out = append(out, pos)
			if !params[pos].Variadic {
				pos++
			}
		default:
			out = append(out, -1)
		}
	}
	return out
}

// namesType reports whether an argument is a path to a type, or no path:
// what an optional parameter before a variadic reference takes.
func (c *Checker) namesType(e ast.Expr, sc *resolve.Scope, file *resolve.File) bool {
	pe, ok := e.(ast.PathExpr)
	if !ok || pe.Path().N == nil {
		return true
	}
	n := c.lookupPath(sc, file, off(pe.N), resolve.PathSegs(pe.Path().N), nil)
	return n != nil && (c.IsType(n) || resolve.IsBuiltin(n))
}

// args checks arguments against parameters: named ones must exist,
// positional ones fill parameters as ArgSlots says, and each value fits its
// parameter's type.
func (c *Checker) args(args ast.Args, params []Param, what string, sc *resolve.Scope, file *resolve.File, required bool) {
	c.argList(args.Args(), args, params, what, sc, file, required)
}

// argList checks some of a call's arguments, as args does; whole is the
// call's argument list, where a missing argument is reported.
func (c *Checker) argList(list []ast.Arg, whole ast.Args, params []Param, what string, sc *resolve.Scope, file *resolve.File, required bool) {
	given := map[string]bool{}
	slots := c.argSlots(list, params, sc, file)
	// A <named> variadic takes name = value pairs or positional values,
	// one form per call.
	var namedForm, posForm ast.Arg
	for i, a := range list {
		switch a := a.(type) {
		case ast.PositionalArg:
			if slots[i] < 0 {
				c.errorf(file, a.N, "too-many-arguments", "%s takes %d positional argument%s", what, len(params), plural(len(params)))
				c.expr(a.Expr(), sc, file, nil)
				continue
			}
			p := params[slots[i]]
			given[p.Name] = true
			if p.Variadic {
				if p.Named {
					if posForm == nil {
						posForm = a
					}
					if namedForm != nil {
						c.errorf(file, a.N, "argument-form", "%s takes its %s as name = value pairs or as positional values, not both", what, p.Name)
					}
				}
				c.variadic(a.Expr(), p, sc, file)
			} else {
				c.value(a.Expr(), p.Type, sc, file, &p)
			}
		case ast.NamedArg:
			id := a.Ident()
			if id == nil {
				continue
			}
			p := findParam(params, id.Text)
			if p == nil && slots[i] >= 0 && params[slots[i]].Named {
				vp := params[slots[i]]
				given[vp.Name] = true
				if namedForm == nil {
					namedForm = a
				}
				if posForm != nil {
					c.errorf(file, a.N, "argument-form", "%s takes its %s as name = value pairs or as positional values, not both", what, vp.Name)
				}
				c.value(a.Expr(), vp.Type, sc, file, &vp)
				continue
			}
			if p == nil {
				c.errorf(file, a.N, "unknown-argument", "%s takes no argument %s%s", what, id.Text, closestParam(params, id.Text))
				c.expr(a.Expr(), sc, file, nil)
				continue
			}
			given[p.Name] = true
			if p.Variadic {
				c.variadic(a.Expr(), *p, sc, file)
			} else {
				c.value(a.Expr(), p.Type, sc, file, p)
			}
		}
	}
	if !required {
		return
	}
	for _, p := range params {
		if !p.Optional && !p.Variadic && !given[p.Name] {
			at := whole.N
			c.errorf(file, at, "missing-argument", "%s needs the argument %s", what, p.Name)
		}
	}
}

// pick selects the signature of a declaration with <overload>s: the first,
// in declaration order, whose parameters accept the arguments. When none
// does, the one with the fewest errors is returned, the first of those,
// and its errors are what the call reports.
func (c *Checker) pick(d *resolve.Node, args ast.Args, instance *resolve.Node, sc *resolve.Scope, file *resolve.File) *resolve.Node {
	if d == nil || len(d.Overloads) == 0 {
		return d
	}
	best, fewest := d, -1
	for _, k := range append([]*resolve.Node{d}, d.Overloads...) {
		n := c.misfits(k, args, instance, sc, file)
		if n == 0 {
			return k
		}
		if fewest < 0 || n < fewest {
			best, fewest = k, n
		}
	}
	return best
}

// fits reports whether arguments check against a signature without errors.
func (c *Checker) fits(k *resolve.Node, args ast.Args, instance *resolve.Node, sc *resolve.Scope, file *resolve.File) bool {
	return c.misfits(k, args, instance, sc, file) == 0
}

// misfits counts the errors arguments have against a signature.
func (c *Checker) misfits(k *resolve.Node, args ast.Args, instance *resolve.Node, sc *resolve.Scope, file *resolve.File) int {
	saved, savedStrict := c.diags, c.strict
	uses := make(map[*resolve.Local]int, len(c.LocalUses))
	for l, n := range c.LocalUses {
		uses[l] = n
	}
	c.diags, c.strict = nil, true
	params := c.KindParams(k, instance)
	if instance == nil {
		params = c.Params(k)
	}
	c.args(args, params, k.Name, sc, file, c.IsKind(k))
	n := 0
	for _, d := range c.diags {
		if d.Severity == diag.Error {
			n++
		}
	}
	c.diags, c.strict, c.LocalUses = saved, savedStrict, uses
	return n
}

// variadic checks the values of a <variadic> parameter: any number of
// positional arguments, or one list.
func (c *Checker) variadic(e ast.Expr, p Param, sc *resolve.Scope, file *resolve.File) {
	if arr, ok := e.(ast.ArrayExpr); ok {
		for _, x := range arr.Exprs() {
			c.value(x, p.Type, sc, file, &p)
		}
		return
	}
	c.value(e, p.Type, sc, file, &p)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// --- anonymous nodes and calls ---

func (c *Checker) anon(n *resolve.Node) {
	p := calleePath(n)
	if p == nil {
		return
	}
	segs := resolve.PathSegs(p)
	sc, file := n.Decl.Scope, n.Decl.File
	var args ast.Args
	var flags ast.Flags
	if n.Decl.N.Kind == syntax.Invoke {
		inv := ast.Invoke{N: n.Decl.N}
		args, flags = inv.Args(), inv.Flags()
	}
	b := c.lookupBinding(sc, file, off(p), segs)
	if b.Local != nil {
		c.LocalUses[b.Local]++
		c.args(args, nil, segs[0], sc, file, false)
		return
	}
	if b.Node == nil && len(segs) == 1 {
		b.Node = c.acceptedNamed(n.Parent, segs[0])
	}
	if b.Node == nil {
		if c.methodCall(n, segs, p, args, sc, file) {
			return
		}
		c.errorf(file, p, "unresolved", "unknown kind or call %s%s", strings.Join(segs, "."), c.closest(sc, segs[0]))
		c.argExprs(args, sc, file)
		return
	}
	d := b.Node
	if m := c.metaOf(n).decl; m != nil {
		d = m
	}
	c.Refs[p] = d
	switch {
	case c.isInvocable(d):
		c.invocation(n, d, args, sc, file)
	case IsStd(d, "schema", "schema.expects"):
		c.expectsCall(n)
	case c.IsKind(d):
		c.kindFlags(flags, d, sc, file)
		c.flagGroups(flags.Idents(), file)
		c.args(args, c.KindParams(d, n), "kind "+d.Name, sc, file, true)
	case c.IsType(d):
		c.construct(d, args, sc, file)
	default:
		c.call(d, args, sc, file)
	}
	if n.Value != nil {
		c.expr(n.Value, n.Body, file, nil)
	}
}

// listMethods change a list or field in place, as in requires.add(x).
var listMethods = map[string]bool{"add": true, "remove": true, "insert": true, "append": true, "prepend": true}

// methodCall accepts `field.method(…)` on a field the node's kind or type
// declares, such as `requires.add(checks.e2e)` or `ci.timeout.remove()`.
func (c *Checker) methodCall(n *resolve.Node, segs []string, p *syntax.Node, args ast.Args, sc *resolve.Scope, file *resolve.File) bool {
	if len(segs) < 2 || !listMethods[segs[len(segs)-1]] {
		return false
	}
	host := n.Parent
	for i, s := range segs[:len(segs)-1] {
		if ch := host.Child(s); ch != nil {
			host = ch
			continue
		}
		if i == 0 {
			if b := c.lookupBinding(sc, file, off(p), segs[:1]); b.Node != nil {
				host = b.Node
				continue
			}
		}
		if _, ok := c.Field(host, s); !ok {
			return false
		}
		host = nil
		break
	}
	c.argExprs(args, sc, file)
	return true
}

func (c *Checker) argExprs(args ast.Args, sc *resolve.Scope, file *resolve.File) {
	for _, a := range args.Args() {
		switch a := a.(type) {
		case ast.PositionalArg:
			c.expr(a.Expr(), sc, file, nil)
		case ast.NamedArg:
			c.expr(a.Expr(), sc, file, nil)
		}
	}
}

// construct checks a constructor call: named arguments are the type's
// members.
func (c *Checker) construct(t *resolve.Node, args ast.Args, sc *resolve.Scope, file *resolve.File) {
	if a := c.aliasOf(t); a != nil {
		t = a
	}
	for _, a := range args.Args() {
		switch a := a.(type) {
		case ast.PositionalArg:
			c.expr(a.Expr(), sc, file, nil)
		case ast.NamedArg:
			id := a.Ident()
			if id == nil {
				continue
			}
			if resolve.IsBuiltin(t) || c.typeOpen(t) {
				c.expr(a.Expr(), sc, file, nil)
				continue
			}
			f, ok := c.typeMember(t, id.Text, map[*resolve.Node]bool{})
			if !ok {
				if p := findParam(c.Params(t), id.Text); p != nil {
					c.value(a.Expr(), p.Type, sc, file, p)
					continue
				}
				c.errorf(file, a.N, "unknown-field", "%s has no member %s%s", t.Name, id.Text, c.closestMember(t, id.Text))
				c.expr(a.Expr(), sc, file, nil)
				continue
			}
			if c.literalSet(id.Text, f, a.N, file) {
				continue
			}
			c.value(a.Expr(), f.Type, sc, file, nil)
		}
	}
}

// call checks a call of a func, task, op or macro: named arguments are its
// parameters.
func (c *Checker) call(d *resolve.Node, args ast.Args, sc *resolve.Scope, file *resolve.File) {
	d = c.pick(d, args, nil, sc, file)
	params := c.Params(d)
	if len(params) == 0 {
		c.argExprs(args, sc, file)
		return
	}
	c.args(args, params, d.Name, sc, file, false)
}

// --- sets, enters and values ---

func (c *Checker) setValue(n *resolve.Node) {
	if n.Value == nil || n.Parent == nil {
		return
	}
	site := n.ValueSite
	if site.N != nil && site.N.Kind == syntax.MapEntry && c.Open(n.Parent) {
		c.expr(n.Value, site.Scope, site.File, nil)
		return
	}
	f, ok := c.Field(n.Parent, n.Name)
	if !ok && c.entryKind(n.Parent) {
		t := c.EntryTarget(n.Parent)
		what := []string{}
		for _, ek := range c.EntryKinds(c.KindOf(n.Parent)) {
			what = append(what, ek[0].Name)
		}
		c.errorf(site.File, pathNode(site.N), "unknown-entry", "%s isn't a %s of %s%s", n.Name, strings.Join(what, " or "), qualified(t), c.closestEntry(n.Parent, t, n.Name))
		c.entryValue(n.Value, Field{Name: n.Name, Entry: true}, site.Scope, site.File)
		return
	}
	if !ok && c.acceptsTypes(c.KindOf(n.Parent)) && c.aliasOf(n) != nil {
		// An alias in a body that declares types, as a format's.
		c.expr(n.Value, site.Scope, site.File, nil)
		return
	}
	if !ok {
		c.errorf(site.File, pathNode(site.N), "unknown-field", "%s has no field %s%s", describe(c, n.Parent), n.Name, c.closestField(n.Parent, n.Name))
		c.expr(n.Value, site.Scope, site.File, nil)
		return
	}
	if f.Flag {
		c.value(n.Value, ty{decl: builtin("Bool")}, site.Scope, site.File, nil)
		return
	}
	if f.Entry {
		if f.Decl != nil {
			c.Refs[pathNode(site.N)] = f.Decl
		}
		c.entryValue(n.Value, f, site.Scope, site.File)
		return
	}
	if _, isMap := n.Value.(ast.MapExpr); isMap && f.Type.decl != nil && !c.typeOpen(f.Type.decl) && !resolve.IsBuiltin(f.Type.decl) {
		// The keys were bound as members and are checked one by one.
		return
	}
	c.value(n.Value, f.Type, site.Scope, site.File, nil)
}

// entryValue checks the value of an `entries_from` kind's entry: a kind
// that the entry's `accept(binding = …, kind = …)` names, called or bare,
// whose named arguments are its own parameters or, placing one of them,
// the parameters of the member the entry is named after, as `tenant =
// header("Tenant")` places the call's parameter tenant. A named argument
// whose value calls a kind places a parameter even where the kind has a
// parameter of that name too, as `id = tag(0)` beside `method(id)`.
func (c *Checker) entryValue(e ast.Expr, f Field, sc *resolve.Scope, file *resolve.File) {
	want := func(x *resolve.Node) bool {
		return c.IsKind(x) && (f.Value == nil || c.Fits(x, []*resolve.Node{f.Value}) || c.IsKindOrExtends(x, f.Value))
	}
	var home *resolve.Node
	if f.Value != nil {
		home = f.Value.Parent
	}
	d, pe, args, flags := c.kindCallee(e, want, home, sc, file)
	if pe == nil {
		c.expr(e, sc, file, nil)
		return
	}
	if d == nil {
		c.argExprs(args, sc, file)
		return
	}
	if !want(d) {
		what := "a kind"
		if f.Value != nil {
			what = f.Value.Name
		}
		c.errorf(file, pe.N, "entry", "%s is bound with %s, and %s isn't one", f.Name, what, d.Name)
		c.argExprs(args, sc, file)
		return
	}
	var bound []Param
	if f.Decl != nil {
		bound = c.Params(f.Decl)
	}
	placement := func(x ast.Expr) bool {
		var callee ast.Expr
		switch x := x.(type) {
		case ast.CallExpr:
			callee = x.Callee()
		case ast.PathExpr:
			callee = x
		default:
		}
		pe, ok := callee.(ast.PathExpr)
		if !ok {
			return false
		}
		segs := resolve.PathSegs(pe.Path().N)
		k := c.lookupPath(sc, file, off(pe.N), segs, c.IsKind)
		if (k == nil || !c.IsKind(k)) && len(segs) == 1 && d.Parent != nil {
			k = d.Parent.Child(segs[0])
		}
		return k != nil && c.IsKind(k)
	}
	var own []ast.Arg
	for _, a := range args.Args() {
		na, ok := a.(ast.NamedArg)
		if !ok || na.Ident() == nil {
			own = append(own, a)
			continue
		}
		name := na.Ident().Text
		if findParam(bound, name) != nil && (placement(na.Expr()) || findParam(c.KindParams(d, nil), name) == nil) {
			c.placement(na.Expr(), d, sc, file)
			continue
		}
		own = append(own, a)
	}
	d = c.pickIn(d, own, sc, file)
	c.kindFlags(flags, d, sc, file)
	c.flagGroups(flags.Idents(), file)
	params := c.KindParams(d, nil)
	for i := 0; i < len(own); i++ {
		na, ok := own[i].(ast.NamedArg)
		if !ok || na.Ident() == nil || findParam(params, na.Ident().Text) != nil || namedVariadic(params) >= 0 {
			continue
		}
		hint := closestParam(params, na.Ident().Text)
		if hint == "" {
			hint = closestParam(bound, na.Ident().Text)
		}
		c.errorf(file, na.N, "unknown-argument", "%s takes no argument %s, and %s has no parameter %s%s", d.Name, na.Ident().Text, f.Name, na.Ident().Text, hint)
		c.expr(na.Expr(), sc, file, nil)
		own = append(own[:i], own[i+1:]...)
		i--
	}
	c.argList(own, args, params, "kind "+d.Name, sc, file, true)
}

// placement checks where an entry places a parameter: a kind of the entry
// kind's own package, as `header("Tenant")` of std/http.
func (c *Checker) placement(e ast.Expr, entry *resolve.Node, sc *resolve.Scope, file *resolve.File) {
	pkg := entry.Parent
	want := func(x *resolve.Node) bool { return c.IsKind(x) && (pkg == nil || x.Parent == pkg) }
	d, pe, args, flags := c.kindCallee(e, want, pkg, sc, file)
	if pe == nil {
		c.expr(e, sc, file, nil)
		return
	}
	if d == nil {
		c.argExprs(args, sc, file)
		return
	}
	if !want(d) {
		where := "its binding's package"
		if pkg != nil {
			where = pkg.Name
		}
		c.errorf(file, pe.N, "entry", "%s doesn't place a parameter in %s: use a placement of %s", d.Name, entry.Name, where)
		c.argExprs(args, sc, file)
		return
	}
	d = c.pickIn(d, args.Args(), sc, file)
	c.kindFlags(flags, d, sc, file)
	c.args(args, c.KindParams(d, nil), "kind "+d.Name, sc, file, true)
}

// kindCallee reads a kind written called or bare, as `get("/x")` or
// `method`, and resolves it, preferring a declaration want takes; a name
// written alone that nothing in scope declares is looked up in home, the
// package of the binding kind, too.
func (c *Checker) kindCallee(e ast.Expr, want func(*resolve.Node) bool, home *resolve.Node, sc *resolve.Scope, file *resolve.File) (*resolve.Node, *ast.PathExpr, ast.Args, ast.Flags) {
	var callee ast.Expr
	var args ast.Args
	var flags ast.Flags
	switch x := e.(type) {
	case ast.CallExpr:
		callee, args, flags = x.Callee(), x.Args(), x.Flags()
	case ast.PathExpr:
		callee = x
	default:
		return nil, nil, args, flags
	}
	pe, ok := callee.(ast.PathExpr)
	if !ok {
		return nil, nil, args, flags
	}
	segs := resolve.PathSegs(pe.Path().N)
	if d := c.lookupPath(sc, file, off(pe.N), segs, want); d != nil && want(d) {
		c.Refs[pe.Path().N] = d
		return d, &pe, args, flags
	}
	if home != nil && len(segs) == 1 {
		if d := home.Child(segs[0]); d != nil && want(d) {
			c.Refs[pe.Path().N] = d
			return d, &pe, args, flags
		}
	}
	return c.pathRef(pe.Path().N, sc, file, nil), &pe, args, flags
}

// pickIn is pick for some of a call's arguments.
func (c *Checker) pickIn(d *resolve.Node, list []ast.Arg, sc *resolve.Scope, file *resolve.File) *resolve.Node {
	if d == nil || len(d.Overloads) == 0 {
		return d
	}
	for _, k := range append([]*resolve.Node{d}, d.Overloads...) {
		saved, savedStrict := c.diags, c.strict
		c.diags, c.strict = nil, true
		c.argList(list, ast.Args{}, c.KindParams(k, nil), k.Name, sc, file, true)
		ok := !c.diags.HasErrors()
		c.diags, c.strict = saved, savedStrict
		if ok {
			return k
		}
	}
	return d
}

// entryKind reports whether a node is an instance of an `entries_from`
// kind whose bound node resolves.
func (c *Checker) entryKind(n *resolve.Node) bool {
	k := c.KindOf(n)
	return k != nil && c.EntriesFrom(k) != "" && c.EntryTarget(n) != nil
}

// closestEntry suggests the member of a bound node closest to a name.
func (c *Checker) closestEntry(n, t *resolve.Node, name string) string {
	var cands []string
	for _, ch := range t.Children {
		if ch.Name != "" {
			if _, ok := c.entryField(n, c.KindOf(n), ch.Name); ok {
				cands = append(cands, ch.Name)
			}
		}
	}
	return suggest(name, cands)
}

func describe(c *Checker, n *resolve.Node) string {
	what := qualified(n)
	if what == "" {
		what = "the root"
	}
	if k := c.KindOf(n); k != nil {
		return fmt.Sprintf("%s (a %s)", what, k.Name)
	}
	if t := c.TypeOf(n); t != nil {
		return fmt.Sprintf("%s (a %s)", what, t.Name)
	}
	return what
}

// annotatedName is the name a statement of a binding names the node whose
// annotations are being checked by: Note, or Note.title for a member.
func (c *Checker) annotatedName() string {
	n := c.annotated
	if n == nil || n.Name == "" {
		return ""
	}
	if p := n.Parent; p != nil && p.Name != "" && c.IsType(p) {
		return p.Name + "." + n.Name
	}
	return n.Name
}

func builtin(name string) *resolve.Node {
	return resolve.Builtins().Node.Child(name)
}

// --- annotations ---

func (c *Checker) annotation(s resolve.Site) {
	a := ast.Annotation{N: s.N}
	segs := resolve.PathSegs(a.Path().N)
	if len(segs) == 0 {
		return
	}
	d := c.lookupPath(s.Scope, s.File, off(s.N), segs, c.IsAnnotation)
	core := false
	if len(segs) == 1 {
		if x := c.coreAnnotation(s.Scope, s.File, off(s.N), segs[0]); x != nil {
			d, core = x, true
		}
	}
	if d == nil || !c.IsAnnotation(d) {
		if hint := TransportAnnotation(segs); hint != "" && strings.HasPrefix(hint, "write json.") {
			c.errorf(s.File, a.Path().N, "encoding-annotation", "@%s puts an encoding's option on the contract, which a binding or format states now: %s", strings.Join(segs, "."), hint)
			if d == nil {
				c.argExprs(a.Args(), s.Scope, s.File)
			}
			return
		}
		if hint := TransportAnnotationOn(segs, c.annotatedName()); hint != "" {
			c.errorf(s.File, a.Path().N, "transport-annotation", "@%s binds the contract to a transport, which a binding does now: %s", strings.Join(segs, "."), hint)
			if d == nil {
				c.argExprs(a.Args(), s.Scope, s.File)
			}
			return
		}
	}
	if d == nil {
		c.errorf(s.File, a.Path().N, "unresolved", "unknown annotation @%s%s", strings.Join(segs, "."), c.closestWhere(s.Scope, segs[0], c.IsAnnotation))
		c.argExprs(a.Args(), s.Scope, s.File)
		return
	}
	if !c.IsAnnotation(d) {
		c.errorf(s.File, a.Path().N, "not-an-annotation", "%s is not an annotation", strings.Join(segs, "."))
		return
	}
	if len(segs) == 1 && !core {
		if forms := c.ambiguousAnnotation(s.Scope, segs[0]); len(forms) > 1 {
			c.errorf(s.File, a.Path().N, "ambiguous", "@%s is declared by more than one imported package: write %s", segs[0], strings.Join(forms, " or "))
		}
	}
	c.Refs[a.Path().N] = d
	for _, f := range a.Flags().Idents() {
		c.flag(f, d, s.Scope, s.File)
	}
	c.flagGroups(a.Flags().Idents(), s.File)
	c.args(a.Args(), c.Params(d), "@"+d.Name, s.Scope, s.File, len(a.Flags().Idents()) == 0)
}

// coreAnnotation is the annotation of the core, std/core or std/spec,
// that an unqualified name means wherever the core is in scope: the core
// is always there, so a package's annotation of the same name, as
// std/proto's `status`, is written qualified, as `@proto.status`. A name
// the tree declares itself shadows the core.
func (c *Checker) coreAnnotation(sc *resolve.Scope, file *resolve.File, at int, name string) *resolve.Node {
	if sc == nil {
		return nil
	}
	var out *resolve.Node
	sc.Each(name, file, at, func(b resolve.Binding) bool {
		if b.Local != nil {
			return false
		}
		n := b.Node
		if n == nil || !c.IsAnnotation(n) || n.Decl.File == nil {
			return true
		}
		if id := n.Decl.File.ID; id == stdFile("core") || id == stdFile("spec") {
			out = n
			return false
		}
		if !n.Decl.File.ID.IsStd() && c.Tree != nil && c.Tree.Find(n.Path()) == n {
			return false // the tree's own declaration shadows the core
		}
		return true
	})
	return out
}

// ambiguousAnnotation returns each package-qualified form of an
// unqualified annotation name, as @proto.status and @sparrow.status, when the
// innermost scope that binds it as an annotation does so through more than
// one imported package. A name the tree declares itself shadows imports.
func (c *Checker) ambiguousAnnotation(sc *resolve.Scope, name string) []string {
	seen := map[*resolve.Scope]bool{}
	var forms []string
	var walk func(sc *resolve.Scope) bool
	walk = func(sc *resolve.Scope) bool {
		for ; sc != nil; sc = sc.Parent {
			if seen[sc] {
				return false
			}
			seen[sc] = true
			if sc.Node != nil {
				if n := sc.Node.Child(name); n != nil && c.IsAnnotation(n) {
					return true
				}
			}
			pkgs := map[*resolve.Node]bool{}
			for _, p := range sc.Imports {
				n := p.Lookup(name)
				if n == nil || !c.IsAnnotation(n) || n.Parent == nil || pkgs[n.Parent] {
					continue
				}
				pkgs[n.Parent] = true
				forms = append(forms, "@"+n.Parent.Name+"."+name)
			}
			if len(forms) > 0 {
				return true
			}
			for _, a := range sc.Also {
				if walk(a) {
					return true
				}
			}
		}
		return false
	}
	walk(sc)
	sort.Strings(forms)
	return forms
}

// --- suggestions ---

// closest suggests the closest name in scope, leaving out flags, which are
// a namespace of their own.
func (c *Checker) closest(sc *resolve.Scope, name string) string {
	if sc == nil {
		return ""
	}
	var cands []string
	sc.Names(func(n string, b resolve.Binding) {
		if b.Node == nil || !c.IsFlag(b.Node) {
			cands = append(cands, n)
		}
	})
	return suggest(name, cands)
}

func (c *Checker) closestWhere(sc *resolve.Scope, name string, pred func(*resolve.Node) bool) string {
	if sc == nil {
		return ""
	}
	var cands []string
	sc.Names(func(n string, b resolve.Binding) {
		if pred == nil || (b.Node != nil && pred(b.Node)) {
			cands = append(cands, n)
		}
	})
	return suggest(name, cands)
}

func (c *Checker) closestField(n *resolve.Node, name string) string {
	var cands []string
	if k := c.KindOf(n); k != nil {
		for _, p := range c.KindParams(k, n) {
			cands = append(cands, p.Name)
		}
		for _, ch := range k.Children {
			if ch.Name != "" {
				cands = append(cands, ch.Name)
			}
		}
	}
	if t := c.TypeOf(n); t != nil {
		for _, ch := range t.Children {
			cands = append(cands, ch.Name)
		}
	}
	for _, ch := range n.Children {
		cands = append(cands, ch.Name)
	}
	return suggest(name, cands)
}

func (c *Checker) closestMember(t *resolve.Node, name string) string {
	var cands []string
	for _, ch := range t.Children {
		cands = append(cands, ch.Name)
	}
	return suggest(name, cands)
}

func closestParam(ps []Param, name string) string {
	var cands []string
	for _, p := range ps {
		cands = append(cands, p.Name)
	}
	return suggest(name, cands)
}

// suggest names the closest candidate within a small edit distance.
func suggest(name string, cands []string) string {
	best, bestD := "", 3
	sort.Strings(cands)
	for _, cand := range cands {
		if cand == "" || cand == name {
			continue
		}
		if d := distance(strings.ToLower(name), strings.ToLower(cand)); d < bestD {
			best, bestD = cand, d
		}
	}
	if best == "" {
		return ""
	}
	return "; did you mean " + best + "?"
}

func distance(a, b string) int {
	if len(a) > 40 || len(b) > 40 {
		return 99
	}
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// paramOrder reports a kind's or an annotation's required parameter that
// follows an optional or a variadic one: required parameters come first,
// so a node can always give them positionally.
func (c *Checker) paramOrder(n *resolve.Node) {
	loose := ""
	for _, p := range c.Params(n) {
		switch {
		case p.Optional || p.Variadic:
			if loose == "" {
				loose = p.Name
			}
		case loose != "":
			c.errorf(n.Decl.File, p.N, "param-order", "required parameter %s follows %s; declare required parameters first", p.Name, loose)
		}
	}
}
