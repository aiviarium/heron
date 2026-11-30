// Package bind reads a tree's bindings: the nodes of the binding kinds
// transport packages declare, such as `notes_http: http.binding(notes)`,
// each exposing a service's calls and notifications over one transport.
// A binding kind is a kind with `entries_from`: its first argument is the
// service it binds, its entries are named after the service's calls and
// notifications, and its other statements, such as `server(…)` and
// `code(…)`, are anonymous nodes in its body. A Sparrow facet holds
// `service(…)` blocks that are bindings of their own.
//
// The RPC projection, the interpreter, the docs and the lints all read
// bindings through this package, so they agree on what each one exposes.
package bind

import (
	"sort"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
	"github.com/aiviarium/heron/internal/core/types"
)

// Binding is one binding node: a service exposed over one transport.
type Binding struct {
	// Node is the binding's node, as notes_http, or a facet's service
	// block, an anonymous node.
	Node *resolve.Node
	// Kind is the binding kind's path in its package, as "http.binding",
	// "proto.service", "jsonrpc.binding", "ws.socket" or
	// "sparrow.service"; for a kind of another package, its path there.
	Kind string
	// Transport is the name of the package that declares the kind, as
	// "http" or "proto".
	Transport string
	// Package is the package node that declares the kind.
	Package *resolve.Node
	// Service is the service it binds, or nil when its argument doesn't
	// resolve.
	Service *resolve.Node
	// Args are the binding kind's arguments, Flags its flags.
	Args  Args
	Flags []string
	// AllCalls is the all_calls flag: every call the binding doesn't list
	// is bound too, with the kind's defaults.
	AllCalls bool
	// Entries are the calls and notifications it exposes, in the order
	// written; with all_calls, every one in the service's order.
	Entries []*Entry
	// Stmts are the statements of its body, as server(…) and code(…).
	Stmts []*Stmt
	// Facet is the facet a Sparrow service block stands in, or nil.
	Facet *Facet

	entries map[*resolve.Node]*Entry
}

// Facet is a node that holds bindings rather than being one: a Sparrow
// facet with its service blocks.
type Facet struct {
	Node      *resolve.Node
	Kind      string
	Transport string
	Args      Args
	Flags     []string
	Services  []*Binding
	Stmts     []*Stmt
}

// Entry is one call or notification a binding exposes.
type Entry struct {
	// Name is the entry's name, the call's.
	Name string
	// Call is the call or notification it's named after.
	Call *resolve.Node
	// Kind is the name of the kind of the entry's value, as "get",
	// "method" or "notification"; "" for one all_calls binds.
	Kind string
	// Args are the value's own arguments, Flags its flags.
	Args  Args
	Flags []string
	// Place holds where the entry places the call's parameters, by
	// parameter name, as tenant = header("Tenant").
	Place map[string]*Placement
	// Site is the entry's `name = value` member; nil for one all_calls
	// binds.
	Site resolve.Site
	// Implicit marks an entry all_calls binds.
	Implicit bool
	// Stmts are the statements of the entry's block, as returns(…) in
	// `create = post("/notes") { returns(…) }`.
	Stmts []*Stmt
	// Binding is the binding the entry belongs to.
	Binding *Binding
}

// Placement is where an entry places one parameter: a kind of the
// binding's package called with its arguments, as header("Tenant").
type Placement struct {
	Kind  string
	Args  Args
	Flags []string
	Site  resolve.Site
}

// Stmt is a statement of a binding's or facet's body: an anonymous node
// such as server("https://…") or code(NoteNotFound, NOT_FOUND).
type Stmt struct {
	Node *resolve.Node
	// Kind is the name of the kind it's an instance of, as "server" or
	// "code", or of the func it calls, as "keys" of json.keys(camel).
	Kind string
	// Pkg is the name of the package that declares the kind or func, as
	// "apis" or "json"; "" when it doesn't resolve.
	Pkg string
	// Func marks a statement that calls a func, as an encoding's
	// statements do.
	Func  bool
	Args  Args
	Flags []string
	// Target is the node its first reference argument names, as the error
	// of code(NoteNotFound, …) or the member of field(Parcel.id, 1); nil
	// when it has none or it doesn't resolve.
	Target *resolve.Node
	// Rest are its arguments without the one naming the target, as the
	// code of code(NoteNotFound, NOT_FOUND).
	Rest Args
}

// Site is the statement's site.
func (s *Stmt) Site() resolve.Site { return s.Node.Decl }

// Args are a call's arguments: positional ones in order, and named ones by
// name.
type Args struct {
	Pos   []ast.Expr
	Named map[string]ast.Expr
	// Site is where they were written, for positions.
	Site resolve.Site
}

// Get returns the positional argument at index (-1 for none) or the one
// named name.
func (a Args) Get(index int, name string) ast.Expr {
	if e := a.Named[name]; e != nil {
		return e
	}
	if index >= 0 && index < len(a.Pos) {
		return a.Pos[index]
	}
	return nil
}

// String returns an argument's text: a string's value, or the expression
// as written.
func (a Args) String(index int, name string) string { return Text(a.Get(index, name)) }

// SiteOf is the site of one of the arguments.
func (a Args) SiteOf(e ast.Expr) resolve.Site {
	if e == nil {
		return a.Site
	}
	return resolve.Site{File: a.Site.File, N: e.Syntax(), Scope: a.Site.Scope}
}

// Text is an expression's text: a string's value, or the expression as
// written, trimmed.
func Text(e ast.Expr) string {
	if e == nil {
		return ""
	}
	if v, ok := resolve.StringValue(e.Syntax()); ok {
		return v
	}
	return strings.TrimSpace(e.Syntax().Text())
}

// Variant is an enum value written bare or qualified, as no_side_effects
// or Idempotency.no_side_effects.
func Variant(e ast.Expr) string {
	t := Text(e)
	if i := strings.LastIndex(t, "."); i >= 0 {
		t = t[i+1:]
	}
	return t
}

// Variants reads a list of enum values, or one.
func Variants(e ast.Expr) []string {
	if e == nil {
		return nil
	}
	if a, ok := e.(ast.ArrayExpr); ok {
		var out []string
		for _, x := range a.Exprs() {
			out = append(out, Variant(x))
		}
		return out
	}
	return []string{Variant(e)}
}

func argsOf(list ast.Args, site resolve.Site) Args {
	a := Args{Named: map[string]ast.Expr{}, Site: site}
	for _, x := range list.Args() {
		switch x := x.(type) {
		case ast.PositionalArg:
			a.Pos = append(a.Pos, x.Expr())
		case ast.NamedArg:
			if x.Ident() != nil {
				a.Named[x.Ident().Text] = x.Expr()
			}
		}
	}
	return a
}

func flagsOf(fl ast.Flags) []string {
	if fl.N == nil {
		return nil
	}
	var out []string
	for _, t := range fl.Idents() {
		out = append(out, t.Text)
	}
	return out
}

// Has reports whether a flag is among flags.
func Has(flags []string, f string) bool {
	for _, x := range flags {
		if x == f {
			return true
		}
	}
	return false
}

// IsBinding reports whether a node is an instance of a binding kind: a
// kind whose `entries_from` names the service it binds.
func IsBinding(c *types.Checker, n *resolve.Node) bool {
	k := c.KindOf(n)
	return k != nil && c.EntriesFrom(k) != ""
}

// IsFacet reports whether a node holds bindings in its body, as a Sparrow
// facet holds its service blocks.
func IsFacet(c *types.Checker, n *resolve.Node) bool {
	if n.Name == "" || IsBinding(c, n) {
		return false
	}
	k := c.KindOf(n)
	if k == nil {
		return false
	}
	// A kind whose body takes a binding kind, as a Sparrow facet takes
	// service blocks, holds bindings even while it has none, as a facet
	// that takes every service of the interface it implements.
	for _, a := range c.AcceptEntries(k) {
		if a.Kind != nil && c.EntriesFrom(a.Kind) != "" {
			return true
		}
	}
	for _, ch := range n.Children {
		if ch.Shape == resolve.ShapeAnon && IsBinding(c, ch) {
			return true
		}
	}
	return false
}

// kindName is a kind's path in its package, as http.binding, and the
// package's name.
func kindName(c *types.Checker, n *resolve.Node) (path, pkg string, pkgNode *resolve.Node) {
	k := c.KindOf(n)
	if k == nil {
		return "", "", nil
	}
	path = k.Path()
	if p := k.Parent; p != nil {
		pkg, pkgNode = p.Name, p
	}
	return path, pkg, pkgNode
}

// Read reads one binding node, or nil when n isn't one.
func Read(c *types.Checker, n *resolve.Node) *Binding {
	if !IsBinding(c, n) {
		return nil
	}
	b := &Binding{Node: n, entries: map[*resolve.Node]*Entry{}}
	b.Kind, b.Transport, b.Package = kindName(c, n)
	b.Args = argsOf(project.KindArgs(n), n.Decl)
	b.Flags = project.KindFlags(n)
	b.AllCalls = Has(b.Flags, "all_calls")
	b.Service = c.EntryTarget(n)
	listed := map[*resolve.Node]bool{}
	for _, ch := range n.Children {
		switch ch.Shape {
		case resolve.ShapeSet:
			e := readEntry(c, b, ch)
			if e == nil {
				continue
			}
			if e.Call != nil {
				if listed[e.Call] {
					continue
				}
				listed[e.Call] = true
				b.entries[e.Call] = e
			}
			b.Entries = append(b.Entries, e)
		case resolve.ShapeAnon:
			if s := readStmt(c, ch); s != nil {
				b.Stmts = append(b.Stmts, s)
			}
		}
	}
	if b.AllCalls && b.Service != nil {
		k := c.KindOf(n)
		for _, m := range Members(c, b.Service) {
			if listed[m] {
				continue
			}
			ok := false
			for _, ek := range c.EntryKinds(k) {
				if mk := c.KindOf(m); mk != nil && c.Fits(mk, []*resolve.Node{ek[0]}) {
					ok = true
				}
			}
			if !ok {
				continue
			}
			e := &Entry{Name: m.Name, Call: m, Implicit: true, Binding: b, Place: map[string]*Placement{}}
			b.entries[m] = e
			b.Entries = append(b.Entries, e)
		}
		order := map[*resolve.Node]int{}
		for i, m := range Members(c, b.Service) {
			order[m] = i + 1
		}
		sort.SliceStable(b.Entries, func(i, j int) bool {
			return order[b.Entries[i].Call] < order[b.Entries[j].Call]
		})
	}
	return b
}

// Members are a service's calls and notifications in the order written,
// its own and then those of the services it implements that it doesn't
// declare again.
func Members(c *types.Checker, svc *resolve.Node) []*resolve.Node {
	var out []*resolve.Node
	seen := map[string]bool{}
	visited := map[*resolve.Node]bool{}
	var walk func(s *resolve.Node)
	walk = func(s *resolve.Node) {
		if s == nil || visited[s] {
			return
		}
		visited[s] = true
		for _, ch := range s.Children {
			if ch.Name == "" || seen[ch.Name] || !IsExchange(c, ch) {
				continue
			}
			seen[ch.Name] = true
			out = append(out, ch)
		}
		for _, i := range Implements(c, s) {
			walk(i)
		}
	}
	walk(svc)
	return out
}

// Implements are the services a service names in `implements = […]`.
func Implements(c *types.Checker, svc *resolve.Node) []*resolve.Node {
	e := project.KindArg(c, svc, "implements")
	if e == nil {
		return nil
	}
	var exprs []ast.Expr
	if a, ok := e.(ast.ArrayExpr); ok {
		exprs = a.Exprs()
	} else {
		exprs = []ast.Expr{e}
	}
	var out []*resolve.Node
	for _, x := range exprs {
		if t := project.RefTarget(c, x.Syntax(), svc.Decl); t != nil {
			out = append(out, t)
		}
	}
	return out
}

// IsExchange reports whether a node is a call or a notification.
func IsExchange(c *types.Checker, n *resolve.Node) bool {
	switch project.KindPath(c, n) {
	case "types.call", "types.notification":
		return true
	}
	return false
}

// IsNotification reports whether a node is a notification.
func IsNotification(c *types.Checker, n *resolve.Node) bool {
	return project.KindPath(c, n) == "types.notification"
}

// IsService reports whether a node is a service.
func IsService(c *types.Checker, n *resolve.Node) bool {
	return project.KindPath(c, n) == "types.service"
}

func readEntry(c *types.Checker, b *Binding, n *resolve.Node) *Entry {
	if n.Value == nil {
		return nil
	}
	e := &Entry{Name: n.Name, Site: n.ValueSite, Binding: b, Place: map[string]*Placement{}}
	if b.Service != nil {
		if m := entryMember(c, b.Service, n.Name); m != nil {
			e.Call = m
		}
	}
	var params []string
	if e.Call != nil {
		for _, p := range c.Params(e.Call) {
			params = append(params, p.Name)
		}
	}
	site := n.ValueSite
	switch x := n.Value.(type) {
	case ast.CallExpr:
		e.Kind = calleeName(x.Callee())
		e.Flags = flagsOf(x.Flags())
		own := map[string]bool{}
		if k := calleeKind(c, x.Callee()); k != nil {
			for _, p := range c.KindParams(k, nil) {
				own[p.Name] = true
			}
		}
		e.Args = Args{Named: map[string]ast.Expr{}, Site: site}
		for _, a := range x.Args().Args() {
			switch a := a.(type) {
			case ast.PositionalArg:
				e.Args.Pos = append(e.Args.Pos, a.Expr())
			case ast.NamedArg:
				if a.Ident() == nil {
					continue
				}
				name := a.Ident().Text
				if contains(params, name) && (isKindCall(c, a.Expr()) || !own[name]) {
					e.Place[name] = readPlacement(a.Expr(), site)
					continue
				}
				e.Args.Named[name] = a.Expr()
			}
		}
	case ast.PathExpr:
		e.Kind = calleeName(x)
		e.Args = Args{Named: map[string]ast.Expr{}, Site: site}
	default:
	}
	for _, ch := range n.Children {
		if ch.Shape == resolve.ShapeAnon {
			if s := readStmt(c, ch); s != nil {
				e.Stmts = append(e.Stmts, s)
			}
		}
	}
	return e
}

// exprList reads a list of expressions, or one.
func exprList(e ast.Expr) []ast.Expr {
	if a, ok := e.(ast.ArrayExpr); ok {
		return a.Exprs()
	}
	if e == nil {
		return nil
	}
	return []ast.Expr{e}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func entryMember(c *types.Checker, svc *resolve.Node, name string) *resolve.Node {
	for _, m := range Members(c, svc) {
		if m.Name == name {
			return m
		}
	}
	return nil
}

func calleeName(e ast.Expr) string {
	if pe, ok := e.(ast.PathExpr); ok {
		segs := resolve.PathSegs(pe.Path().N)
		if len(segs) > 0 {
			return segs[len(segs)-1]
		}
	}
	return ""
}

func calleeKind(c *types.Checker, e ast.Expr) *resolve.Node {
	pe, ok := e.(ast.PathExpr)
	if !ok {
		return nil
	}
	if d := c.Refs[pe.Path().N]; d != nil && c.IsKind(d) {
		return d
	}
	return nil
}

func isKindCall(c *types.Checker, e ast.Expr) bool {
	switch x := e.(type) {
	case ast.CallExpr:
		return calleeKind(c, x.Callee()) != nil || calleeName(x.Callee()) != ""
	case ast.PathExpr:
		return calleeKind(c, x) != nil
	default:
	}
	return false
}

func readPlacement(e ast.Expr, site resolve.Site) *Placement {
	p := &Placement{Site: resolve.Site{File: site.File, N: e.Syntax(), Scope: site.Scope}}
	switch x := e.(type) {
	case ast.CallExpr:
		p.Kind = calleeName(x.Callee())
		p.Flags = flagsOf(x.Flags())
		p.Args = argsOf(x.Args(), p.Site)
	case ast.PathExpr:
		p.Kind = calleeName(x)
		p.Args = Args{Named: map[string]ast.Expr{}, Site: p.Site}
	default:
	}
	return p
}

// ReadStmt reads an anonymous node of a binding's body as a statement, or
// nil when it isn't one.
func ReadStmt(c *types.Checker, n *resolve.Node) *Stmt { return readStmt(c, n) }

func readStmt(c *types.Checker, n *resolve.Node) *Stmt {
	if n.Decl.N == nil || n.Decl.N.Kind != syntax.Invoke {
		return nil
	}
	inv := ast.Invoke{N: n.Decl.N}
	k := c.KindOf(n)
	fn := false
	if k == nil {
		if d := c.Refs[inv.Path().N]; d != nil && project.KindPath(c, d) == "core.func" {
			k, fn = d, true
		}
	}
	name := ""
	if k != nil {
		name = k.Name
	} else {
		name = resolve.PathText(inv.Path().N)
	}
	s := &Stmt{Node: n, Kind: name, Func: fn, Args: argsOf(inv.Args(), n.Decl), Flags: flagsOf(inv.Flags())}
	if k != nil && k.Parent != nil {
		s.Pkg = k.Parent.Name
	}
	s.Rest = s.Args
	if k != nil {
		var params []types.Param
		if fn {
			params = c.Params(k)
		} else {
			params = c.KindParams(k, n)
		}
		slots := c.ArgSlots(inv.Args(), params, n.Decl.Scope, n.Decl.File)
		for i, a := range inv.Args().Args() {
			if slots[i] < 0 {
				continue
			}
			p := params[slots[i]]
			if !strings.HasPrefix(p.TypeName(), "Ref") && !isRefParam(p) {
				continue
			}
			var e ast.Expr
			rest := Args{Named: map[string]ast.Expr{}, Site: s.Args.Site}
			switch a := a.(type) {
			case ast.PositionalArg:
				e = a.Expr()
				for _, x := range s.Args.Pos {
					if x.Syntax() != e.Syntax() {
						rest.Pos = append(rest.Pos, x)
					}
				}
				rest.Named = s.Args.Named
			case ast.NamedArg:
				e = a.Expr()
				rest.Pos = s.Args.Pos
				for k, v := range s.Args.Named {
					if v.Syntax() != e.Syntax() {
						rest.Named[k] = v
					}
				}
			}
			if e != nil {
				s.Target = project.RefTarget(c, e.Syntax(), n.Decl)
				s.Rest = rest
			}
			break
		}
	}
	return s
}

func isRefParam(p types.Param) bool {
	if p.N == nil {
		return false
	}
	t := ast.Param{N: p.N}.Type()
	nt, ok := t.(ast.NamedType)
	if !ok {
		return false
	}
	segs := resolve.PathSegs(nt.Path().N)
	return len(segs) > 0 && segs[len(segs)-1] == "Ref"
}

// ReadFacet reads a node that holds bindings, or nil.
func ReadFacet(c *types.Checker, n *resolve.Node) *Facet {
	if !IsFacet(c, n) {
		return nil
	}
	f := &Facet{Node: n}
	f.Kind, f.Transport, _ = kindName(c, n)
	f.Args = argsOf(project.KindArgs(n), n.Decl)
	f.Flags = project.KindFlags(n)
	for _, ch := range n.Children {
		if ch.Shape != resolve.ShapeAnon {
			continue
		}
		if b := Read(c, ch); b != nil {
			b.Facet = f
			f.Services = append(f.Services, b)
			continue
		}
		if s := readStmt(c, ch); s != nil {
			f.Stmts = append(f.Stmts, s)
		}
	}
	return f
}

// Entry returns the binding's entry for a call or notification, or nil.
func (b *Binding) Entry(call *resolve.Node) *Entry {
	for call != nil && call.Origin != nil {
		call = call.Origin
	}
	return b.entries[call]
}

// StmtsOf returns the statements of a kind, as "server".
func (b *Binding) StmtsOf(kind string) []*Stmt { return stmtsOf(b.Stmts, kind) }

// StmtsOf returns the facet's statements of a kind.
func (f *Facet) StmtsOf(kind string) []*Stmt { return stmtsOf(f.Stmts, kind) }

func stmtsOf(ss []*Stmt, kind string) []*Stmt {
	var out []*Stmt
	for _, s := range ss {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

// Servers are the URLs of a binding's server(…) statements, and its
// facet's.
func (b *Binding) Servers() []string {
	var out []string
	for _, s := range b.StmtsOf("server") {
		if v := s.Args.String(0, "url"); v != "" {
			out = append(out, v)
		}
	}
	if b.Facet != nil {
		for _, s := range b.Facet.StmtsOf("server") {
			if v := s.Args.String(0, "url"); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// Name is the binding's name: its node's, or for a facet's service block,
// the facet's.
func (b *Binding) Name() string {
	if b.Node.Name != "" {
		return b.Node.Name
	}
	if b.Facet != nil {
		return b.Facet.Node.Name
	}
	return ""
}

// Named is the node a script names the binding by: the binding's own, or
// a service block's facet.
func (b *Binding) Named() *resolve.Node {
	if b.Node.Name == "" && b.Facet != nil {
		return b.Facet.Node
	}
	return b.Node
}

// Set is every binding of a tree, read once.
type Set struct {
	// Bindings are the tree's bindings in tree order, a facet's service
	// blocks in their place.
	Bindings []*Binding
	Facets   []*Facet
	byCall   map[*resolve.Node][]*Entry
	byNode   map[*resolve.Node]*Binding
	byFacet  map[*resolve.Node]*Facet
}

// All reads every binding and facet of a tree's own, and of the trees it's
// checked against, such as a fixture's context.
func All(t *resolve.Tree, c *types.Checker) *Set {
	s := &Set{byCall: map[*resolve.Node][]*Entry{}, byNode: map[*resolve.Node]*Binding{}, byFacet: map[*resolve.Node]*Facet{}}
	var walk func(n *resolve.Node)
	walk = func(n *resolve.Node) {
		for _, ch := range n.Children {
			if ch.Shape == resolve.ShapeMounted || ch.Decl.File != nil && ch.Decl.File.ID.IsStd() {
				continue
			}
			if f := ReadFacet(c, ch); f != nil {
				s.Facets = append(s.Facets, f)
				s.byFacet[ch] = f
				for _, b := range f.Services {
					s.add(b)
				}
				continue
			}
			if b := Read(c, ch); b != nil {
				s.add(b)
				continue
			}
			walk(ch)
		}
	}
	walk(t.Root)
	return s
}

func (s *Set) add(b *Binding) {
	s.Bindings = append(s.Bindings, b)
	s.byNode[b.Node] = b
	for _, e := range b.Entries {
		if e.Call != nil {
			s.byCall[e.Call] = append(s.byCall[e.Call], e)
		}
	}
}

// Of returns the binding a node is, or nil.
func (s *Set) Of(n *resolve.Node) *Binding { return s.byNode[n] }

// FacetOf returns the facet a node is, or nil.
func (s *Set) FacetOf(n *resolve.Node) *Facet { return s.byFacet[n] }

// EntriesOf returns the entries that expose a call or notification, one
// per binding, in tree order.
func (s *Set) EntriesOf(call *resolve.Node) []*Entry {
	for call != nil && call.Origin != nil {
		call = call.Origin
	}
	return s.byCall[call]
}

// OfService returns a service's bindings in tree order.
func (s *Set) OfService(svc *resolve.Node) []*Binding {
	var out []*Binding
	for _, b := range s.Bindings {
		if b.Service == svc {
			out = append(out, b)
		}
	}
	return out
}

// Transport returns the bindings of one transport, as "proto".
func (s *Set) Transport(name string) []*Binding {
	var out []*Binding
	for _, b := range s.Bindings {
		if b.Transport == name {
			out = append(out, b)
		}
	}
	return out
}

// Names lists bindings' names, sorted.
func Names(bs []*Binding) []string {
	var out []string
	seen := map[string]bool{}
	for _, b := range bs {
		n := b.Name()
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
