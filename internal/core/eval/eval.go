package eval

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
	"github.com/aiviarium/heron/internal/core/types"
)

// Machine runs code of one checked tree.
type Machine struct {
	Tree     *resolve.Tree
	Types    *types.Checker
	Registry *registry.Registry
	Caps     Caps
	// Dir is where relative paths in run, read and write start: the
	// project's root.
	Dir string
	// Permit, when set, decides what run, read and write may reach; nil
	// allows everything.
	Permit Permit
	// OnEvent, when set, receives what the run did, in order: the run
	// record is written from these.
	OnEvent func(Event)
	// State holds the fields code set on nodes, as in `db.ready = true`.
	State map[*resolve.Node]map[string]Value

	active  map[*resolve.Node]bool
	lets    map[*resolve.Local]Value
	values  map[*resolve.Node]Value
	emits   []*[]string
	depth   int
	tempDir string
	// evaluating counts the tree evaluations under way, such as a computed
	// value or a macro's expansion, during which no op is called.
	evaluating int
	// site is the invocation a macro is expanding at, while it does: a
	// reference written into its source is written as a path from there.
	site *resolve.Site
	// binds are the tree's bindings, read on the first call through one.
	binds *bind.Set
}

// New returns a machine for a checked tree.
func New(t *resolve.Tree, c *types.Checker, r *registry.Registry, caps Caps) *Machine {
	if r == nil {
		r = registry.New()
	}
	return &Machine{
		Tree: t, Types: c, Registry: r, Caps: caps,
		State:  map[*resolve.Node]map[string]Value{},
		active: map[*resolve.Node]bool{},
		lets:   map[*resolve.Local]Value{},
		values: map[*resolve.Node]Value{},
	}
}

// Close removes what the run made for itself, such as temp(…) files.
func (m *Machine) Close() error {
	if m.tempDir == "" || m.Caps.Files == nil {
		return nil
	}
	err := m.Caps.Files.RemoveAll(m.tempDir)
	m.tempDir = ""
	return err
}

// Event is one thing a run did.
type Event struct {
	Kind  EventKind
	Name  string // the func, task, step or field
	Args  map[string]Value
	Value Value // the result, the value set or the line logged
	Err   error
	Depth int // how many calls deep it happened
}

// EventKind says what an event records.
type EventKind string

// The event kinds.
const (
	EventCall    EventKind = "call"    // a func, task or op call, after it returned
	EventStep    EventKind = "step"    // a trailing block, as in check("x") { … }, after it ran
	EventLog     EventKind = "log"     // a line of log(…)
	EventSet     EventKind = "set"     // node.field = value
	EventProcess EventKind = "process" // a process run(…) started, after it exited
)

func (m *Machine) event(e Event) {
	e.Depth = m.depth
	if m.OnEvent != nil {
		m.OnEvent(e)
	}
}

// Args are the arguments of a call from Go: positional ones fill the
// parameters in order, named ones by name.
type Args struct {
	Positional []Value
	Named      map[string]Value
}

// Error is a fault in code, such as an unknown name or a wrong operand. It
// fails the run; unlike a Throw, attempt(…) doesn't catch it.
type Error struct {
	File string
	Line int
	Col  int
	Msg  string
}

func (e *Error) Error() string {
	if e.File == "" {
		return e.Msg
	}
	return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Col, e.Msg)
}

// Throw is an error a func or op threw, as a Heron value such as a
// ProcessError record. attempt(…) turns it into a Result.
type Throw struct {
	Value *Record
}

func (t *Throw) Error() string {
	if msg, ok := t.Value.Fields["message"].(string); ok {
		return t.Value.Type + ": " + msg
	}
	return t.Value.Type
}

// Thrown makes a throw of an error type with members.
func Thrown(typ string, fields map[string]Value) *Throw {
	return &Throw{Value: &Record{Type: typ, Fields: fields}}
}

// --- entry points ---

// Call calls a func or task with arguments and returns its result.
func (m *Machine) Call(ctx context.Context, fn *resolve.Node, args Args) (Value, error) {
	return m.callNode(ctx, fn, callArgs{pos: args.Positional, named: args.Named}, nil, nil)
}

// RunCode runs the `do` code a node holds, such as a hook's `setup do { … }`
// or the `do { … }` among a node's members, with vars visible as locals.
func (m *Machine) RunCode(ctx context.Context, n *resolve.Node, vars map[string]Value) (Value, error) {
	return m.runCode(ctx, n, vars)
}

// Expand runs a macro and returns the source it produces: its template, or
// what its `do` body emits, joined by newlines.
func (m *Machine) Expand(ctx context.Context, macro *resolve.Node, args Args) (string, error) {
	return m.expand(ctx, macro, callArgs{pos: args.Positional, named: args.Named})
}

// ExpandAt expands a macro invoked in structure, as `resource_ops(name =
// "category")` in an api body: its arguments are evaluated where the
// invocation stands, then it expands as Expand does.
func (m *Machine) ExpandAt(ctx context.Context, macro *resolve.Node, at resolve.Site, args ast.Args) (string, error) {
	f := &frame{scope: at.Scope, file: at.File, vars: map[string]Value{}}
	if at.Scope != nil {
		f.node = at.Scope.Node
	}
	m.evaluating++
	ca, err := m.args(ctx, f, args)
	m.evaluating--
	if err != nil {
		return "", err
	}
	outer := m.site
	m.site = &at
	defer func() { m.site = outer }()
	return m.expand(ctx, macro, ca)
}

func (m *Machine) expand(ctx context.Context, macro *resolve.Node, args callArgs) (string, error) {
	vars, err := m.bind(ctx, macro, args, nil)
	if err != nil {
		return "", err
	}
	m.evaluating++
	defer func() { m.evaluating-- }()
	if len(macro.Code) > 0 {
		var out []string
		m.emits = append(m.emits, &out)
		defer func() { m.emits = m.emits[:len(m.emits)-1] }()
		if _, err := m.runCode(ctx, macro, vars); err != nil {
			return "", err
		}
		return strings.Join(out, "\n"), nil
	}
	if macro.SourceSite.N != nil {
		if macro.Source == nil || macro.Source.Template == nil {
			return "", m.errorf(macro.SourceSite, nil, "macro %s: its source can't be read", macro.Name)
		}
		// The whole file is the template, filled as a multi-line string
		// is, with what it reads named from the macro's scope.
		f := m.frameOf(macro, vars)
		f.file = macro.Source
		v, err := m.strParts(ctx, f, macro.Source.Template.Children, true, nil)
		if err != nil {
			return "", err
		}
		return m.source(v), nil
	}
	if macro.Value == nil {
		return "", m.errorf(macro.ValueSite, nil, "macro %s has no template", macro.Name)
	}
	v, err := m.expr(ctx, m.frameOf(macro, vars), macro.Value)
	if err != nil {
		return "", err
	}
	return m.source(v), nil
}

// source is a value's string form as a macro writes it into source: a
// reference, while the macro expands at an invocation, as a path that
// resolves to the same node from there (see refPath); any other value as
// Str gives it.
func (m *Machine) source(v Value) string {
	if r, ok := v.(Ref); ok && m.site != nil {
		return refPath(*m.site, r.Node)
	}
	return Str(v)
}

// refPath writes a reference to a node as a path that resolves to it from
// a site, as the macros section of the spec says: a node of the site's own
// tree by its path from the root, and a node of a package by a path its
// package qualifies, through the package's node (as
// `authoring.kinds.one_kind`) or, for a node outside one, the folder name
// it's imported by (as `people.editor`). The first of these that resolves
// to the node from the site is written, and the node's own path when none
// does.
func refPath(at resolve.Site, n *resolve.Node) string {
	p := n.Path()
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	pkg := root.Package
	if pkg == nil || at.Scope == nil || root == siteRoot(at.Scope) {
		return p
	}
	var cands []string
	segs := strings.Split(p, ".")
	if c := root.Child(segs[0]); c != nil && resolve.IsPackageNode(c) {
		cands = append(cands, p)
	}
	if pkg.Alias != "" {
		cands = append(cands, pkg.Alias+"."+p)
	}
	cands = append(cands, p)
	for _, c := range cands {
		if resolvesTo(at.Scope, strings.Split(c, "."), n) {
			return c
		}
	}
	return p
}

// siteRoot is the root of the tree a scope belongs to.
func siteRoot(sc *resolve.Scope) *resolve.Node {
	for ; sc != nil; sc = sc.Parent {
		if n := sc.Node; n != nil {
			for n.Parent != nil {
				n = n.Parent
			}
			return n
		}
	}
	return nil
}

// resolvesTo reports whether a path names a node from a scope, through any
// binding of its first segment, as the checker resolves a reference.
func resolvesTo(sc *resolve.Scope, segs []string, want *resolve.Node) bool {
	found := false
	sc.Each(segs[0], nil, -1, func(b resolve.Binding) bool {
		n := b.Node
		for _, s := range segs[1:] {
			if n == nil {
				break
			}
			n = n.Child(s)
		}
		if n != nil && (n == want || n.Origin == want) {
			found = true
			return false
		}
		return true
	})
	return found
}

// --- frames and locals ---

// frame is where code runs: the node it belongs to, the scope names
// resolve in, and the locals bound so far.
type frame struct {
	node  *resolve.Node
	scope *resolve.Scope
	file  *resolve.File
	vars  map[string]Value
	up    *frame // the enclosing block of the same call
}

func (f *frame) get(name string) (Value, bool) {
	for x := f; x != nil; x = x.up {
		if v, ok := x.vars[name]; ok {
			return v, true
		}
	}
	return nil, false
}

func (f *frame) child() *frame {
	return &frame{node: f.node, scope: f.scope, file: f.file, vars: map[string]Value{}, up: f}
}

func (m *Machine) frameOf(n *resolve.Node, vars map[string]Value) *frame {
	sc := n.Body
	file := n.Decl.File
	if sc == nil {
		sc = n.Decl.Scope
	}
	if vars == nil {
		vars = map[string]Value{}
	}
	return &frame{node: n, scope: sc, file: file, vars: vars}
}

func (m *Machine) errorf(s resolve.Site, at *syntax.Node, format string, args ...any) error {
	e := &Error{Msg: fmt.Sprintf(format, args...)}
	f := s.File
	if at == nil {
		at = s.N
	}
	if f != nil {
		e.File = string(f.ID)
		if at != nil {
			start, _ := at.Span()
			e.Line, e.Col = syntax.LineCol(f.Src, start)
		}
	}
	return e
}

func (m *Machine) errAt(f *frame, at *syntax.Node, format string, args ...any) error {
	return m.errorf(resolve.Site{File: f.file, N: at}, at, format, args...)
}

// --- calls ---

// callArgs are evaluated arguments.
type callArgs struct {
	pos   []Value
	named map[string]Value
}

// step is a trailing block of a call.
type step struct {
	f    *frame
	code ast.Code
}

func (m *Machine) callNode(ctx context.Context, n *resolve.Node, args callArgs, st *step, at *frame) (Value, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.isTypeLike(n) {
		return m.construct(n, args)
	}
	if m.isOp(n) {
		return m.callOp(ctx, n, args, at)
	}
	if _, e := m.entryOf(n); e != nil {
		return m.callOp(ctx, n, args, at)
	}
	kind := m.kindName(n)
	key := qualified(n)
	native := natives[key]
	if native == nil && kind != "func" && kind != "task" && kind != "macro" && m.Registry.Func(key) == nil {
		where := resolve.Site{}
		if at != nil {
			where.File = at.file
		}
		return nil, m.errorf(where, nil, "%s can't be called: it is no func, task or type", n.Path())
	}
	if kind == "macro" {
		return nil, m.errorf(n.Decl, nil, "macro %s is invoked in structure, not called from code", n.Name)
	}
	if m.active[n] {
		return nil, m.errorf(n.Decl, nil, "%s calls itself; code has no recursion", n.Name)
	}
	vars, err := m.bind(ctx, n, args, at)
	if err != nil {
		return nil, err
	}
	m.active[n] = true
	m.depth++
	defer func() { delete(m.active, n); m.depth-- }()
	var v Value
	switch {
	case native != nil:
		v, err = native(ctx, m, vars, n)
	case len(n.Code) > 0:
		v, err = m.runCode(ctx, n, vars)
	case n.Value != nil:
		v, err = m.expr(ctx, m.frameOf(n, vars), n.Value)
	case m.Registry.Func(key) != nil:
		v, err = m.callImpl(ctx, n, m.Registry.Func(key).Call, vars, st)
	default:
		err = m.errorf(n.Decl, nil, "%s has no body and no implementation is registered for %s", n.Name, key)
	}
	m.depth--
	m.event(Event{Kind: EventCall, Name: n.Path(), Args: redact(key, vars), Value: v, Err: err})
	m.depth++
	return v, err
}

// redacted are the parameters of funcs whose values stay out of a run's
// record, such as a request's headers, which often carry a token.
var redacted = map[string][]string{"http.request": {"headers"}}

func redact(key string, vars map[string]Value) map[string]Value {
	names := redacted[key]
	if len(names) == 0 {
		return vars
	}
	out := make(map[string]Value, len(vars))
	for k, v := range vars {
		out[k] = v
	}
	for _, name := range names {
		if mp, ok := out[name].(map[string]Value); ok {
			hidden := make(map[string]Value, len(mp))
			for k := range mp {
				hidden[k] = "‹redacted›"
			}
			out[name] = hidden
		}
	}
	return out
}

// callImpl calls a func built into heron, registered under its path.
func (m *Machine) callImpl(ctx context.Context, n *resolve.Node, impl registry.FuncImpl, vars map[string]Value, st *step) (Value, error) {
	call := &registry.FuncCall{Func: qualified(n), Args: map[string]any{}, Dir: m.dirOf(n.Decl.File)}
	for k, v := range vars {
		call.Args[k] = Plain(v)
	}
	if st != nil {
		call.Step = func(ctx context.Context) error {
			_, _, err := m.block(ctx, st.f.child(), st.code)
			return err
		}
	}
	out, err := impl(context.WithValue(ctx, machineKey{}, m), call)
	var th *registry.Thrown
	if errors.As(err, &th) {
		fields := map[string]Value{}
		for k, v := range th.Fields {
			fields[k] = FromPlain(v)
		}
		return nil, Thrown(th.Type, fields)
	}
	if err != nil {
		return nil, err
	}
	return FromPlain(out), nil
}

func (m *Machine) dirOf(f *resolve.File) string {
	if f == nil || f.ID.IsStd() {
		return m.Dir
	}
	return path.Dir(string(f.ID))
}

// bind matches arguments to a declaration's parameters: positional ones in
// order, a <variadic> one taking the rest, named ones by name, and
// defaults for the ones left out.
func (m *Machine) bind(ctx context.Context, n *resolve.Node, args callArgs, at *frame) (map[string]Value, error) {
	params := m.Types.Params(n)
	vars := map[string]Value{}
	where := n.Decl
	if at != nil {
		where = resolve.Site{File: at.file}
	}
	i := 0
	for _, v := range args.pos {
		if i >= len(params) {
			return nil, m.errorf(where, nil, "%s takes %d positional argument%s", n.Name, len(params), plural(len(params)))
		}
		p := params[i]
		if p.Variadic {
			if l, ok := v.([]Value); ok && len(args.pos) == 1 {
				vars[p.Name] = l
			} else {
				l, _ := vars[p.Name].([]Value)
				vars[p.Name] = append(l, v)
			}
			continue
		}
		vars[p.Name] = v
		i++
	}
	for k, v := range args.named {
		found := false
		for _, p := range params {
			if p.Name == k {
				found = true
			}
		}
		if !found {
			return nil, m.errorf(where, nil, "%s takes no argument %s", n.Name, k)
		}
		vars[k] = v
	}
	for _, p := range params {
		if _, ok := vars[p.Name]; ok {
			continue
		}
		if p.Variadic {
			vars[p.Name] = []Value{}
			continue
		}
		if p.N != nil {
			if d := (ast.Param{N: p.N}).Default(); d != nil {
				v, err := m.expr(ctx, m.frameOf(n, vars), d)
				if err != nil {
					return nil, err
				}
				vars[p.Name] = v
				continue
			}
		}
		if p.Optional {
			vars[p.Name] = nil
			continue
		}
		return nil, m.errorf(where, nil, "%s needs the argument %s", n.Name, p.Name)
	}
	return vars, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// qualified is the path a declaration is registered by: its path in the
// package that declares it, such as "process.run".
func qualified(n *resolve.Node) string {
	for n.Origin != nil {
		n = n.Origin
	}
	return n.Path()
}

// kindName is the name of a node's kind when the kind is one of std/core's
// code kinds: func, task or macro.
func (m *Machine) kindName(n *resolve.Node) string {
	if m.Types == nil {
		return ""
	}
	k := m.Types.KindOf(n)
	if k == nil {
		return ""
	}
	for _, name := range []string{"func", "task", "macro"} {
		if types.IsStd(k, "core", "core."+name) {
			return name
		}
	}
	return ""
}

func (m *Machine) isTypeLike(n *resolve.Node) bool {
	return resolve.IsBuiltin(n) || m.Types.IsType(n)
}

// construct makes a value of a type: a record from named arguments, or a
// type when every argument is one, as in List(Pet).
func (m *Machine) construct(n *resolve.Node, args callArgs) (Value, error) {
	allTypes := len(args.pos)+len(args.named) > 0 && len(args.named) == 0
	for _, a := range args.pos {
		if _, ok := a.(TypeValue); !ok {
			allTypes = false
		}
	}
	if allTypes {
		tv := TypeValue{Node: n}
		for _, a := range args.pos {
			tv.Args = append(tv.Args, a.(TypeValue))
		}
		return tv, nil
	}
	if len(args.pos) == 1 && len(args.named) == 0 {
		// A conversion, such as String(42) or Int("3").
		return convert(n.Name, args.pos[0])
	}
	if len(args.pos) > 0 {
		return nil, &Error{Msg: fmt.Sprintf("%s takes its members by name", n.Name)}
	}
	fields := map[string]Value{}
	for k, v := range args.named {
		fields[k] = v
	}
	for k, v := range literalMembers(n) {
		fields[k] = v
	}
	return &Record{Type: n.Name, Fields: fields}, nil
}

// --- code ---

// runCode runs every `do` block a node holds, in reading order, and returns
// the value of a `return`.
func (m *Machine) runCode(ctx context.Context, n *resolve.Node, vars map[string]Value) (Value, error) {
	for _, site := range n.Code {
		var code ast.Code
		switch site.N.Kind {
		case syntax.DoBlock:
			code = ast.DoBlock{N: site.N}.Code()
		case syntax.Action:
			code = ast.Action{N: site.N}.DoBlock().Code()
		default:
			continue
		}
		f := &frame{node: n, scope: site.Scope, file: site.File, vars: map[string]Value{}}
		for k, v := range vars {
			f.vars[k] = v
		}
		v, returned, err := m.block(ctx, f, code)
		if err != nil {
			return nil, err
		}
		if returned {
			return v, nil
		}
	}
	return nil, nil
}

// block runs statements top to bottom. It returns the value of the last
// expression statement, which is what an `if` or a `for` used as an
// expression yields, and whether a `return` ended it.
func (m *Machine) block(ctx context.Context, f *frame, code ast.Code) (Value, bool, error) {
	if code.N == nil {
		return nil, false, nil
	}
	var last Value
	for _, s := range code.Stmts() {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		last = nil
		switch s := s.(type) {
		case ast.LetStmt:
			id := s.Ident()
			if id == nil {
				continue
			}
			if _, dup := f.vars[id.Text]; dup {
				return nil, false, m.errAt(f, s.N, "%s is already bound in this block; locals never change", id.Text)
			}
			v, err := m.flow(ctx, f, s.Expr())
			if err != nil {
				return nil, false, err
			}
			if r, ok := v.(returned); ok {
				return r.v, true, nil
			}
			f.vars[id.Text] = v
		case ast.AssignStmt:
			if err := m.assign(ctx, f, s); err != nil {
				return nil, false, err
			}
		case ast.ReturnStmt:
			var v Value
			if e := s.Expr(); e != nil {
				var err error
				if v, err = m.flow(ctx, f, e); err != nil {
					return nil, false, err
				}
				if r, ok := v.(returned); ok {
					return r.v, true, nil
				}
			}
			return v, true, nil
		case ast.ExprStmt:
			var v Value
			var err error
			if s.Code().N != nil {
				v, err = m.stepCall(ctx, f, s.Expr(), s.Code())
			} else {
				v, err = m.flow(ctx, f, s.Expr())
			}
			if err != nil {
				return nil, false, err
			}
			if r, ok := v.(returned); ok {
				return r.v, true, nil
			}
			last = v
		case ast.CommentLine:
		case ast.ErrorNode:
			return nil, false, m.errAt(f, s.N, "this statement doesn't parse")
		default:
		}
	}
	return last, false, nil
}

// returned carries a `return` out of an `if` or `for` body.
type returned struct{ v Value }

// flow evaluates an expression that may contain blocks with `return`:
// an `if` or a `for`. A return inside comes back as a returned value.
func (m *Machine) flow(ctx context.Context, f *frame, e ast.Expr) (Value, error) {
	switch e := e.(type) {
	case ast.IfExpr:
		return m.ifExpr(ctx, f, e)
	case ast.ForExpr:
		return m.forExpr(ctx, f, e)
	default:
		return m.expr(ctx, f, e)
	}
}

func (m *Machine) ifExpr(ctx context.Context, f *frame, e ast.IfExpr) (Value, error) {
	c, err := m.expr(ctx, f, e.Cond())
	if err != nil {
		return nil, err
	}
	b, ok := c.(bool)
	if !ok {
		return nil, m.errAt(f, e.Cond().Syntax(), "if needs a Bool, got %s", TypeName(c))
	}
	var code ast.Code
	switch {
	case b:
		code = e.Then()
	case e.ElseIf().N != nil:
		return m.ifExpr(ctx, f, e.ElseIf())
	case e.Else().N != nil:
		code = e.Else()
	default:
		return nil, nil
	}
	v, ret, err := m.block(ctx, f.child(), code)
	if err != nil {
		return nil, err
	}
	if ret {
		return returned{v}, nil
	}
	return v, nil
}

func (m *Machine) forExpr(ctx context.Context, f *frame, e ast.ForExpr) (Value, error) {
	coll, err := m.expr(ctx, f, e.Expr())
	if err != nil {
		return nil, err
	}
	var items []Value
	switch c := coll.(type) {
	case []Value:
		items = c
	case map[string]Value:
		for _, k := range sortedKeys(c) {
			items = append(items, k)
		}
	case nil:
	default:
		return nil, m.errAt(f, e.Expr().Syntax(), "for iterates a list, a set or a map, not %s", TypeName(coll))
	}
	id := e.Ident()
	out := []Value{}
	for _, it := range items {
		inner := f.child()
		if id != nil {
			inner.vars[id.Text] = it
		}
		v, ret, err := m.block(ctx, inner, e.Code())
		if err != nil {
			return nil, err
		}
		if ret {
			return returned{v}, nil
		}
		out = append(out, v)
	}
	return out, nil
}

// assign runs `node.field = value`, which sets a field of a node that
// exists, such as a resource's state; it never sets a local.
func (m *Machine) assign(ctx context.Context, f *frame, s ast.AssignStmt) error {
	segs := resolve.PathSegs(s.Path().N)
	if len(segs) == 0 {
		return nil
	}
	if _, ok := f.get(segs[0]); ok {
		return m.errAt(f, s.N, "%s is a local, and locals never change; only a node's field can be set", segs[0])
	}
	if len(segs) < 2 {
		return m.errAt(f, s.N, "only a node's field can be set, as in node.%s = …", segs[0])
	}
	b := f.scope.Lookup(segs[0], f.file, off(s.N))
	n := b.Node
	for _, seg := range segs[1 : len(segs)-1] {
		if n == nil {
			break
		}
		n = n.Child(seg)
	}
	if n == nil {
		return m.errAt(f, s.N, "%s is no node", strings.Join(segs[:len(segs)-1], "."))
	}
	v, err := m.expr(ctx, f, s.Expr())
	if err != nil {
		return err
	}
	field := segs[len(segs)-1]
	if m.State[n] == nil {
		m.State[n] = map[string]Value{}
	}
	m.State[n][field] = v
	m.event(Event{Kind: EventSet, Name: n.Path() + "." + field, Value: v})
	return nil
}

func off(n *syntax.Node) int {
	s, _ := n.Span()
	return s
}

// stepCall runs a call with a trailing block, as in check("rejected") { … }:
// the block runs as a named step. A registered func receives the block as
// its Step; any other call names the step with its first argument.
func (m *Machine) stepCall(ctx context.Context, f *frame, e ast.Expr, code ast.Code) (Value, error) {
	st := &step{f: f, code: code}
	ce, isCall := e.(ast.CallExpr)
	name := ""
	if isCall {
		if p, ok := ce.Callee().(ast.PathExpr); ok {
			segs := resolve.PathSegs(p.Path().N)
			if _, local := f.get(segs[0]); !local {
				if n := m.lookupNode(f, segs, p.N); n != nil && m.Registry.Func(qualified(n)) != nil {
					args, err := m.args(ctx, f, ce.Args())
					if err != nil {
						return nil, err
					}
					return m.callNode(ctx, n, args, st, f)
				}
			}
			name = strings.Join(segs, ".")
		}
		args, err := m.args(ctx, f, ce.Args())
		if err != nil {
			return nil, err
		}
		if len(args.pos) > 0 {
			name = Str(args.pos[0])
		}
	}
	m.depth++
	v, _, err := m.block(ctx, f.child(), code)
	m.depth--
	m.event(Event{Kind: EventStep, Name: name, Value: v, Err: err})
	return v, err
}

// lookupNode resolves a path to a node in the tree, or nil.
func (m *Machine) lookupNode(f *frame, segs []string, at *syntax.Node) *resolve.Node {
	b := f.scope.Lookup(segs[0], f.file, off(at))
	n := b.Node
	for _, s := range segs[1:] {
		if n == nil {
			return nil
		}
		n = n.Child(s)
	}
	return n
}

// literalMembers are the values of a type's Literal(v) members, which
// every record of it holds without being set.
func literalMembers(n *resolve.Node) map[string]Value {
	out := map[string]Value{}
	for _, ch := range n.Children {
		if ch.Name == "" || ch.Decl.N == nil || ch.Decl.N.Kind != syntax.Declare {
			continue
		}
		nt, ok := ast.Declare{N: ch.Decl.N}.Type().(ast.NamedType)
		if !ok {
			continue
		}
		segs := resolve.PathSegs(nt.Path().N)
		if len(segs) == 0 || segs[len(segs)-1] != "Literal" {
			continue
		}
		args := nt.Args().Args()
		if len(args) != 1 {
			continue
		}
		pa, ok := args[0].(ast.PositionalArg)
		if !ok {
			continue
		}
		if v, ok := constant(pa.Expr()); ok {
			out[ch.Name] = v
		}
	}
	return out
}

// constant reads a text, number or Bool written as a Literal's value.
func constant(e ast.Expr) (Value, bool) {
	if v, ok := resolve.StringValue(e.Syntax()); ok {
		return v, true
	}
	l, ok := e.(ast.Literal)
	if !ok {
		return nil, false
	}
	switch {
	case l.KwTrue() != nil:
		return true, true
	case l.KwFalse() != nil:
		return false, true
	case l.Number() != nil:
		v, err := parseNumber(l.Number().Text)
		return v, err == nil
	}
	return nil, false
}
