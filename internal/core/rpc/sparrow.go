package rpc

// The Sparrow binding of std/sparrow@2: a sparrow.facet holds service
// blocks, each binding a contract service whose calls and notifications
// are the facet's methods, and the types they reach are the facet's type
// definitions. A facet writes no ids: they're assigned in the order
// written, as Sparrow's FacetBuilder does, by heron's own sparrowschema
// Builder, so the canonical bytes and hashes are protocol v2's. A
// sparrow.interface is the same with every id written, and a facet that
// implements one takes its definitions with their fixed ids.

import (
	"encoding/hex"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	schema "github.com/aiviarium/heron/internal/core/rpc/sparrowschema"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// DefaultSparrowVersion is a facet's version when it sets none.
const DefaultSparrowVersion = "1.0.0"

// maxSafeInt is the largest integer a Sparrow message defines itself
// (core 3.1), 2^53 - 1.
const maxSafeInt = 1<<53 - 1

// SparrowFacet is one facet or interface: its services, and the types and
// sigils their methods reach.
type SparrowFacet struct {
	// ID is the facet id heron gives it for the schema it writes, from 16
	// in the order the facets are declared; a node or hub picks its own.
	// An interface has none.
	ID      uint64
	Name    string
	Version string
	// Interface marks a sparrow.interface.
	Interface bool
	// Camel is case = camel.
	Camel    bool
	Services []*SparrowService
	// Types are the type definitions by id.
	Types   []*SparrowType
	Sigils  []*SparrowSigil
	Retired []schema.Retired
	// Annotations are the facet's own; MethodAnnotations those its
	// method_annotation(…) statements give every method.
	Annotations       schema.Annotations
	MethodAnnotations schema.Annotations
	// DocKey is its doc_key: the annotation its doc comments are written
	// under, or "" for none.
	DocKey string
	// Servers are its server(…) URLs and Gateway its gateway(…) path.
	Servers []string
	Gateway string
	// Implements is the interface the facet implements, or nil.
	Implements *SparrowFacet
	// Def is the facet as built, and Hash its facet hash; for an
	// interface IfaceDef and its interface hash. Nil when it isn't valid.
	Def      *schema.Facet
	IfaceDef *schema.Interface
	Hash     []byte
	// Released is the version recorded in sparrow.lock, or nil.
	Released *LockedFacet

	// Binding is the facet node read as bindings.
	Binding *bind.Facet
	node    *resolve.Node
	byKey   map[string]*SparrowType
	names   map[string]bool
	codes   map[*resolve.Node]*bind.Stmt
	sigils  map[*resolve.Node]*SparrowSigil
	sparse  map[*resolve.Node]bool
	entries map[*resolve.Node]*typeEntry
	removed []*bind.Stmt
}

// HashHex is the facet or interface hash in lower-case hex.
func (f *SparrowFacet) HashHex() string { return hex.EncodeToString(f.Hash) }

// Node is the node that declares the facet.
func (f *SparrowFacet) Node() *resolve.Node { return f.node }

// name writes a name of the contract as the facet's case says.
func (f *SparrowFacet) name(s string) string {
	if f.Camel {
		return schema.Camel(s)
	}
	return s
}

// SparrowService is a service block of a facet, binding a contract
// service.
type SparrowService struct {
	API         *resolve.Node
	Binding     *bind.Binding
	Facet       *SparrowFacet
	ID          uint64
	Name        string
	Methods     []*SparrowMethod
	Doc         string
	Annotations schema.Annotations
	// Removed are the methods its removed(…) statements keep the slots
	// of, by name.
	Removed []string
	hasID   bool
	slots   []methodSlot
}

// methodSlot is a method or a removed method, in the order written.
type methodSlot struct {
	meth    *SparrowMethod
	removed string
}

// SparrowMethod is a call or notification as a method of its facet.
type SparrowMethod struct {
	Op      *resolve.Node
	Service *SparrowService
	ID      uint64
	Name    string
	Kind    Kind
	Input   SparrowRef
	Output  SparrowRef
	// InputType is the struct made from the call's parameters, nil when
	// it takes none, unwraps its one parameter or streams it.
	InputType *SparrowType
	// Errors are the errors the call throws, each with its core code or
	// its own sigil in this facet.
	Errors       []Error
	Notification bool
	Idempotent   bool
	Shared       bool
	ByteStream   bool
	Unwrap       bool
	Annotations  schema.Annotations
	flags        uint64
	hasID        bool
	entry        *bind.Entry
}

// Flags are the method's flags: 0x1 idempotent, 0x2 notification, 0x4
// shared, and 0x8 and 0x10 where its input or output is a stream or
// reaches a byte stream.
func (m *SparrowMethod) Flags() uint64 { return m.flags }

// FlagNames are the method's flags by name.
func (m *SparrowMethod) FlagNames() []string { return flagNames(m.flags) }

func flagNames(fl uint64) []string {
	out := []string{}
	for _, x := range []struct {
		bit  uint64
		name string
	}{{schema.MethodIdempotent, "idempotent"}, {schema.MethodNotification, "notification"}, {schema.MethodShared, "shared"}, {schema.MethodInputEnd, "input_end"}, {schema.MethodOutputEnd, "output_end"}} {
		if fl&x.bit != 0 {
			out = append(out, x.name)
		}
	}
	return out
}

// Shape is the call shape: unary, a stream on either side, an upload or
// download of a byte stream, or a notification.
func (m *SparrowMethod) Shape() string {
	switch {
	case m.Notification:
		return "notification"
	case m.Input.Kind == schema.RefByteStream && m.Output.Kind == schema.RefByteStream:
		return "bidi"
	case m.Input.Kind == schema.RefByteStream:
		return "upload"
	case m.Output.Kind == schema.RefByteStream:
		return "download"
	}
	return m.Kind.Key()
}

// ErrorSigils are the sigils the method returns beyond the core codes.
func (m *SparrowMethod) ErrorSigils() []uint64 {
	out := []uint64{}
	seen := map[uint64]bool{}
	for _, e := range m.Errors {
		if e.SparrowSigil != nil && !seen[e.SparrowSigil.ID] {
			seen[e.SparrowSigil.ID] = true
			out = append(out, e.SparrowSigil.ID)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// SparrowType is a type definition of a facet.
type SparrowType struct {
	Node *resolve.Node // the Heron type; nil for a method's input
	Name string
	Kind schema.TypeKind
	ID   uint64
	// Fields are a struct's fields or a union's variants, by tag,
	// tombstones included.
	Fields []*SparrowField
	// Values are an enum's values.
	Values []*SparrowSigil
	// Target is an alias's type.
	Target      SparrowRef
	Sparse      bool
	Error       bool
	Doc         string
	Annotations schema.Annotations
	// Method is the method whose input the struct is.
	Method *SparrowMethod
	// generic is the declaration a generic type's instance is of.
	generic *resolve.Node
	def     *schema.TypeDef
	entry   *typeEntry
}

// SparrowField is a struct field or a union variant.
type SparrowField struct {
	Tag      uint64
	Name     string
	Type     SparrowRef
	Optional bool
	// Removed marks a tombstone, Deprecated a member with @deprecated.
	Removed    bool
	Deprecated bool
	Node       *resolve.Node
	Doc        string
}

// SparrowRef is a type reference: a built-in TypeId, a type of the facet,
// or a list, map, optional, stream or byte stream.
type SparrowRef struct {
	Kind    schema.RefKind
	Builtin uint64       // a built-in TypeId, when Kind is RefNamed and Type nil
	Type    *SparrowType // a type of the facet
	Elem    *SparrowRef
	Key     *SparrowRef
}

func builtinRef(id uint64) SparrowRef { return SparrowRef{Kind: schema.RefNamed, Builtin: id} }

func wrapRef(k schema.RefKind, e SparrowRef) SparrowRef { return SparrowRef{Kind: k, Elem: &e} }

// Ref is the reference as the schema holds it; the facet's ids must be
// given first.
func (r SparrowRef) Ref() schema.TypeRef {
	switch r.Kind {
	case schema.RefList:
		return schema.ListOf(r.Elem.Ref())
	case schema.RefMap:
		return schema.MapOf(r.Key.Ref(), r.Elem.Ref())
	case schema.RefOptional:
		return schema.OptionalOf(r.Elem.Ref())
	case schema.RefStream:
		return schema.StreamOf(r.Elem.Ref())
	case schema.RefByteStream:
		return schema.ByteStream()
	case schema.RefNamed:
	}
	if r.Type != nil {
		return schema.Named(r.Type.ID)
	}
	return schema.Named(r.Builtin)
}

var builtinNames = [...]string{"unit", "bool", "int", "uint", "float32", "float64", "string", "bytes", "timestamp", "uuid", "dynamic", "symbol"}

// String writes the reference as the docs show it: string, Note,
// list<Scan>, map<string, string>, optional<T>, stream<T>, bytestream.
func (r SparrowRef) String() string {
	switch r.Kind {
	case schema.RefList:
		return "list<" + r.Elem.String() + ">"
	case schema.RefMap:
		return "map<" + r.Key.String() + ", " + r.Elem.String() + ">"
	case schema.RefOptional:
		return "optional<" + r.Elem.String() + ">"
	case schema.RefStream:
		return "stream<" + r.Elem.String() + ">"
	case schema.RefByteStream:
		return "bytestream"
	case schema.RefNamed:
	}
	if r.Type != nil {
		return r.Type.Name
	}
	if r.Builtin < uint64(len(builtinNames)) {
		return builtinNames[r.Builtin]
	}
	return strconv.FormatUint(r.Builtin, 10)
}

// Named is the facet's type the reference names, through a list, map,
// optional or stream, or nil.
func (r SparrowRef) Named() *SparrowType {
	switch {
	case r.Type != nil:
		return r.Type
	case r.Elem != nil:
		return r.Elem.Named()
	}
	return nil
}

// SparrowSigil is an enum value, an error code or a symbol of a facet.
type SparrowSigil struct {
	ID   uint64
	Name string
	Kind schema.SigilKind
	Node *resolve.Node
	// Error is the error of an error sigil.
	Error *resolve.Node
	stmt  *bind.Stmt
	id    int64 // an interface's written id, or -1
}

// typeEntry is a facet's entry for a type: `Note = struct { … }`.
type typeEntry struct {
	node   *resolve.Node // the entry
	kind   string        // struct, union, enum or alias
	id     int64         // -1 when it writes none
	sigils []int64
	tombs  []tombstone
	anns   schema.Annotations
	used   bool
}

// tombstone is a removed(name?: T, after = member) of a struct entry.
type tombstone struct {
	name     string
	typ      Type
	optional bool
	after    string
	doc      string
	site     resolve.Site
}

// SparrowFacetByName returns a facet, or nil.
func (m *Model) SparrowFacetByName(name string) *SparrowFacet {
	for _, f := range m.Facets {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// SparrowInterfaceByName returns an interface, or nil.
func (m *Model) SparrowInterfaceByName(name string) *SparrowFacet {
	for _, f := range m.Interfaces {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// SparrowServiceOf returns the first Sparrow service of a service: a
// facet's, else an interface's; or nil.
func (m *Model) SparrowServiceOf(api *resolve.Node) *SparrowService {
	for _, fs := range [][]*SparrowFacet{m.Facets, m.Interfaces} {
		for _, f := range fs {
			for _, s := range f.Services {
				if s.API == api {
					return s
				}
			}
		}
	}
	return nil
}

// SparrowMethod returns a call's first Sparrow method, or nil.
func (m *Model) SparrowMethod(op *resolve.Node) *SparrowMethod { return m.sparrowOps[op] }

// SparrowTypeOf returns the type definition a Heron type is in a facet,
// or nil.
func (m *Model) SparrowTypeOf(n *resolve.Node) *SparrowType {
	for _, f := range m.Facets {
		for _, t := range f.Types {
			if t.Node == n {
				return t
			}
		}
	}
	return nil
}

var sparrowVersion = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*([-+][0-9A-Za-z.+-]*)?$`)

// intOf reads an integer literal.
func intOf(e ast.Expr) (int64, bool) {
	if e == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(e.Syntax().Text()), 10, 64)
	return n, err == nil
}

// intList reads a list of integers.
func intList(e ast.Expr) []int64 {
	if e == nil {
		return nil
	}
	es := []ast.Expr{e}
	if a, ok := e.(ast.ArrayExpr); ok {
		es = a.Exprs()
	}
	var out []int64
	for _, x := range es {
		if n, ok := intOf(x); ok {
			out = append(out, n)
		}
	}
	return out
}

// writtenID reads an id an interface writes, and reports one a facet
// writes or one out of range.
func (m *Model) writtenID(f *SparrowFacet, e ast.Expr, at resolve.Site, what string) (int64, bool) {
	if e == nil {
		return -1, false
	}
	n, ok := intOf(e)
	if !ok {
		return -1, false
	}
	switch {
	case !f.Interface:
		m.errorf(at, "sparrow-id", "%s has an id, which only a sparrow.interface writes: facet %s gives its ids in the order written", what, f.Name)
		return -1, false
	case n < 0:
		m.errorf(at, "sparrow-id", "%d can't be the id of %s: ids can't be negative", n, what)
		return -1, false
	case n > maxSafeInt:
		m.errorf(at, "sparrow-id", "%d can't be the id of %s: a Sparrow message holds no integer above 2^53 - 1", n, what)
		return -1, false
	}
	return n, true
}

// buildSparrow reads a facet or an interface and its service blocks.
func (m *Model) buildSparrow(fn *bind.Facet, iface bool) *SparrowFacet {
	name := fn.Args.String(0, "name")
	at := fn.Node.Decl
	if e := fn.Args.Get(0, "name"); e != nil {
		at = fn.Args.SiteOf(e)
	}
	what := "facet"
	if iface {
		what = "interface"
	}
	if !schema.IsFacetName(name) {
		m.errorf(at, "sparrow", "%s isn't a valid %s name: write lower-case words, digits and hyphens joined by dots, as acme.parcels", name, what)
		return nil
	}
	seen := m.sparrowFacets
	if iface {
		seen = m.sparrowIfaces
	}
	if prev := seen[name]; prev != nil {
		m.errorf(at, "sparrow", "%s is %s %s, which %s already is: a %s is declared once", fn.Node.Name, what, name, prev.node.Name, what)
		return nil
	}
	f := &SparrowFacet{
		Name: name, Version: DefaultSparrowVersion, Interface: iface, node: fn.Node, Binding: fn,
		Annotations: schema.Annotations{}, MethodAnnotations: schema.Annotations{},
		byKey: map[string]*SparrowType{}, names: map[string]bool{}, codes: map[*resolve.Node]*bind.Stmt{},
		sigils: map[*resolve.Node]*SparrowSigil{}, sparse: map[*resolve.Node]bool{}, entries: map[*resolve.Node]*typeEntry{},
	}
	seen[name] = f
	if e := fn.Args.Get(1, "version"); e != nil {
		v := bind.Text(e)
		if !sparrowVersion.MatchString(v) {
			m.errorf(fn.Args.SiteOf(e), "sparrow", "%s isn't a version: write numbers joined by dots, as 1.2.0", v)
		} else {
			f.Version = v
		}
	}
	f.Camel = bind.Variant(fn.Args.Get(-1, "case")) == "camel"
	f.DocKey = fn.Args.String(-1, "doc_key")
	if !iface {
		if e := fn.Args.Get(-1, "implements"); e != nil {
			t := project.RefTarget(m.r.c, e.Syntax(), fn.Node.Decl)
			if x := m.ifaceOf[t]; x != nil && x.IfaceDef != nil {
				f.Implements = x
			} else if t != nil {
				m.errorf(fn.Args.SiteOf(e), "sparrow", "facet %s implements %s, which isn't a valid sparrow.interface", name, t.Name)
			}
		}
		f.Released = m.lock.facet(name)
	}
	m.sparrowStmts(f, fn.Stmts)
	m.sparrowEntries(f)
	for _, b := range fn.Services {
		if b.Service != nil {
			m.sparrowService(f, b)
		}
	}
	m.reachSparrow(f)
	m.assembleSparrow(f)
	return f
}

// sparrowStmts reads a facet's statements.
func (m *Model) sparrowStmts(f *SparrowFacet, ss []*bind.Stmt) {
	for _, s := range ss {
		// A name with an entry, as sparse(Item) beside Item = struct {…},
		// finds the entry first; the statement means the type.
		if t := s.Target; t != nil && t.Parent == f.node && t.Shape == resolve.ShapeSet {
			if fd, ok := m.r.c.Field(f.node, t.Name); ok && fd.Entry && fd.Decl != nil {
				s.Target = fd.Decl
			}
		}
		switch s.Kind {
		case "server":
			if u := s.Args.String(0, "url"); u != "" {
				f.Servers = append(f.Servers, u)
			}
		case "gateway":
			f.Gateway = s.Args.String(0, "path")
		case "code":
			if s.Target == nil {
				continue
			}
			if f.codes[s.Target] != nil {
				m.errorf(s.Site(), "sparrow", "%s has a code in %s %s already", s.Target.Name, kindWord(f), f.Name)
				continue
			}
			f.codes[s.Target] = s
			code := bind.Variant(s.Rest.Get(0, "code"))
			if c, ok := schema.StatusByName(code); ok && (c.Code == 0 || c.Code > 16) {
				m.errorf(s.Site(), "sparrow", "%s can't answer %s: an error is answered with a code from cancelled to unauthenticated, and %s is the transport's", code, s.Target.Name, code)
			}
		case "sigil":
			if s.Target == nil {
				continue
			}
			sg := &SparrowSigil{Name: s.Target.Name, Kind: schema.SigilError, Error: s.Target, Node: s.Target, stmt: s, id: -1}
			if id, ok := m.writtenID(f, s.Rest.Get(0, "id"), s.Site(), s.Target.Name); ok {
				sg.id = id
			}
			f.sigils[s.Target] = sg
		case "symbol":
			sg := &SparrowSigil{Name: s.Args.String(0, "name"), Kind: schema.SigilSymbol, stmt: s, id: -1}
			if id, ok := m.writtenID(f, s.Args.Get(1, "id"), s.Site(), "symbol "+sg.Name); ok {
				sg.id = id
			}
			f.Sigils = append(f.Sigils, sg)
		case "sparse":
			if s.Target != nil {
				f.sparse[s.Target] = true
			}
		case "removed":
			f.removed = append(f.removed, s)
		case "annotation":
			if v, ok := m.annotationValue(s); ok {
				f.Annotations[s.Args.String(0, "key")] = v
			}
		case "method_annotation":
			if v, ok := m.annotationValue(s); ok {
				f.MethodAnnotations[s.Args.String(0, "key")] = v
			}
		}
	}
	for _, s := range ss {
		if s.Kind == "code" && s.Target != nil && f.sigils[s.Target] != nil {
			m.errorf(f.sigils[s.Target].stmt.Site(), "sparrow", "%s has a core code, code(%s), and a sigil of its own: give it one or the other", s.Target.Name, bind.Variant(s.Rest.Get(0, "code")))
			delete(f.sigils, s.Target)
		}
	}
}

// annotationValue reads an annotation statement's value as a CBOR value.
func (m *Model) annotationValue(s *bind.Stmt) (any, bool) {
	e := s.Args.Get(1, "value")
	v, ok := cborValue(e)
	if !ok && e != nil {
		m.errorf(s.Site(), "sparrow", "the value of annotation %s isn't a literal: write a text, a number, a boolean, or a list or map of them", s.Args.String(0, "key"))
	}
	return v, ok
}

// cborValue reads a literal as a CBOR value: texts, integers, floats,
// booleans, null, lists and maps with text keys.
func cborValue(e ast.Expr) (any, bool) {
	switch x := e.(type) {
	case ast.StringLit:
		s, ok := resolve.StringValue(x.N)
		return s, ok
	case ast.Literal:
		t := strings.TrimSpace(x.N.Text())
		switch t {
		case "true":
			return true, true
		case "false":
			return false, true
		}
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			if n < 0 {
				return n, true
			}
			return uint64(n), true
		}
		if v, err := strconv.ParseFloat(t, 64); err == nil {
			return v, true
		}
	case ast.UnaryExpr:
		if v, ok := cborValue(x.Expr()); ok {
			switch v := v.(type) {
			case uint64:
				return -int64(v), true
			case float64:
				return -v, true
			}
		}
	case ast.PathExpr:
		if resolve.PathText(x.Path().N) == "null" {
			return nil, true
		}
	case ast.ArrayExpr:
		out := []any{}
		for _, y := range x.Exprs() {
			v, ok := cborValue(y)
			if !ok {
				return nil, false
			}
			out = append(out, v)
		}
		return out, true
	case ast.MapExpr:
		out := map[string]any{}
		for _, ent := range x.MapEntries() {
			v, ok := cborValue(ent.Expr())
			if !ok {
				return nil, false
			}
			out[resolve.PathText(ent.Path().N)] = v
		}
		return out, true
	default:
	}
	return nil, false
}

// sparrowEntries reads a facet's type entries, as `Note = struct { … }`.
func (m *Model) sparrowEntries(f *SparrowFacet) {
	c := m.r.c
	for _, ch := range f.node.Children {
		if ch.Shape != resolve.ShapeSet || ch.Value == nil {
			continue
		}
		fd, ok := c.Field(f.node, ch.Name)
		if !ok || !fd.Entry || fd.Decl == nil {
			continue
		}
		k := c.EntryValueKind(ch)
		if k == nil {
			continue
		}
		te := &typeEntry{node: ch, kind: k.Name, id: -1, anns: schema.Annotations{}}
		if call, ok := ch.Value.(ast.CallExpr); ok {
			args := bind.Args{Named: map[string]ast.Expr{}, Site: ch.ValueSite}
			for _, a := range call.Args().Args() {
				switch a := a.(type) {
				case ast.PositionalArg:
					args.Pos = append(args.Pos, a.Expr())
				case ast.NamedArg:
					if a.Ident() != nil {
						args.Named[a.Ident().Text] = a.Expr()
					}
				}
			}
			if id, ok := m.writtenID(f, args.Get(0, "id"), ch.ValueSite, ch.Name); ok {
				te.id = id
			}
			if e := args.Get(1, "sigils"); e != nil {
				if f.Interface {
					te.sigils = intList(e)
				} else {
					m.errorf(ch.ValueSite, "sparrow-id", "%s has sigils, which only a sparrow.interface writes: facet %s gives its ids in the order written", ch.Name, f.Name)
				}
			}
		}
		for _, x := range ch.Children {
			if x.Shape != resolve.ShapeAnon || x.Decl.N == nil || x.Decl.N.Kind != syntax.Invoke {
				continue
			}
			kk := c.KindOf(x)
			switch {
			case kk != nil && kk.Name == "removed":
				if t, ok := m.tombstone(x); ok {
					te.tombs = append(te.tombs, t)
				}
			case kk != nil && kk.Name == "annotation":
				if s := bind.ReadStmt(c, x); s != nil {
					if v, ok := m.annotationValue(s); ok {
						te.anns[s.Args.String(0, "key")] = v
					}
				}
			}
		}
		f.entries[fd.Decl] = te
	}
}

// tombstone reads removed(name?: T, after = member) in a struct block.
func (m *Model) tombstone(x *resolve.Node) (tombstone, bool) {
	t := tombstone{site: x.Decl, doc: DocOf(x)}
	var list *syntax.Node
	for _, ch := range x.Decl.N.Children {
		if n, ok := ch.(*syntax.Node); ok && (n.Kind == syntax.Params || n.Kind == syntax.Args) {
			list = n
		}
	}
	bad := func() (tombstone, bool) {
		m.errorf(x.Decl, "sparrow", "removed(…) in a struct block names the field and its last type, as removed(pinned?: Bool, after = updated_at)")
		return t, false
	}
	if list == nil {
		return bad()
	}
	site := resolve.Site{File: x.Decl.File, N: list, Scope: x.Decl.Scope}
	for _, ch := range list.Children {
		n, ok := ch.(*syntax.Node)
		if !ok {
			continue
		}
		switch n.Kind {
		case syntax.Param:
			p := ast.Param{N: n}
			if p.Ident() != nil {
				t.name = p.Ident().Text
				t.typ = m.r.readType(p.Type(), site, nil)
				t.optional = p.Question() != nil
			}
		case syntax.NamedArg:
			a := ast.NamedArg{N: n}
			if a.Ident() != nil && a.Ident().Text == "after" {
				t.after = strings.TrimSpace(a.Expr().Syntax().Text())
			}
		}
	}
	if t.name == "" || t.typ.Name == "" && len(t.typ.Union) == 0 {
		return bad()
	}
	return t, true
}

// sparrowService reads one service block of a facet.
func (m *Model) sparrowService(f *SparrowFacet, b *bind.Binding) {
	r := m.r
	api := b.Service
	svc := &SparrowService{API: api, Binding: b, Facet: f, Name: b.Args.String(-1, "name"), Doc: DocOf(api), Annotations: schema.Annotations{}}
	if svc.Name == "" {
		svc.Name = Pascal(api.Name)
	}
	if e := b.Args.Get(-1, "id"); e != nil {
		if id, ok := m.writtenID(f, e, b.Args.SiteOf(e), "service "+svc.Name); ok {
			svc.ID, svc.hasID = uint64(id), true
		}
	} else if f.Interface {
		m.errorf(b.Node.Decl, "sparrow-id", "service %s has no id: an interface writes every id, as service(%s, id = 0)", svc.Name, api.Name)
	}
	f.Services = append(f.Services, svc)
	for _, ch := range b.Node.Children {
		switch ch.Shape {
		case resolve.ShapeSet:
			e := b.Entry(entryCall(b, ch))
			if e == nil || e.Call == nil {
				continue
			}
			meth := m.sparrowMethod(f, svc, e)
			for _, x := range ch.Children {
				if s := bind.ReadStmt(r.c, x); s != nil && s.Kind == "annotation" {
					if v, ok := m.annotationValue(s); ok {
						meth.Annotations[s.Args.String(0, "key")] = v
					}
				}
			}
			svc.Methods = append(svc.Methods, meth)
			svc.slots = append(svc.slots, methodSlot{meth: meth})
		case resolve.ShapeAnon:
			s := bind.ReadStmt(r.c, ch)
			if s == nil {
				continue
			}
			switch s.Kind {
			case "removed":
				n := s.Args.String(0, "name")
				if f.Interface {
					m.errorf(s.Site(), "sparrow", "an interface has no retired ids: removed(%s) belongs in a facet", n)
					continue
				}
				svc.Removed = append(svc.Removed, n)
				svc.slots = append(svc.slots, methodSlot{removed: n})
			case "annotation":
				if v, ok := m.annotationValue(s); ok {
					svc.Annotations[s.Args.String(0, "key")] = v
				}
			}
		}
	}
}

// entryCall is the call an entry node of a binding names.
func entryCall(b *bind.Binding, n *resolve.Node) *resolve.Node {
	for _, e := range b.Entries {
		if e.Name == n.Name {
			return e.Call
		}
	}
	return nil
}

// sparrowMethod reads one entry of a service block.
func (m *Model) sparrowMethod(f *SparrowFacet, svc *SparrowService, e *bind.Entry) *SparrowMethod {
	r := m.r
	op := e.Call
	meth := &SparrowMethod{Op: op, Service: svc, Name: f.name(op.Name), Kind: StreamKind(r.c, op), entry: e, Annotations: schema.Annotations{}}
	if n := bind.Text(entryArg(e, -1, "name")); n != "" {
		meth.Name = n
	}
	flag := func(name string) bool {
		return bind.Has(e.Flags, name) || bind.Text(entryArg(e, -1, name)) == "true"
	}
	meth.Idempotent, meth.Shared, meth.ByteStream, meth.Unwrap = flag("idempotent"), flag("shared"), flag("byte_stream"), flag("unwrap")
	meth.Notification = bind.IsNotification(r.c, op)
	if x := entryArg(e, 0, "id"); x != nil {
		if id, ok := m.writtenID(f, x, e.Args.SiteOf(x), "method "+meth.Name); ok {
			meth.ID, meth.hasID = uint64(id), true
		}
	} else if f.Interface {
		m.errorf(e.Site, "sparrow-id", "method %s has no id: an interface writes every id, as %s = method(0)", meth.Name, op.Name)
	}
	meth.Errors = m.errorsOf(op, nil)
	for i := range meth.Errors {
		x := &meth.Errors[i]
		x.SparrowSigil, x.SparrowSigilAt, x.SparrowExplicit = nil, resolve.Site{}, false
		x.Sparrow = SparrowCodeName(x.Status)
		lineage := append([]*resolve.Node{x.Node}, r.c.ErrorAncestors(x.Node)...)
		for _, l := range lineage {
			if s := f.codes[l]; s != nil {
				x.Sparrow, x.SparrowExplicit = bind.Variant(s.Rest.Get(0, "code")), true
				break
			}
			if sg := f.sigils[l]; sg != nil {
				x.Sparrow, x.SparrowSigil, x.SparrowSigilAt = "", sg, sg.stmt.Site()
				break
			}
		}
	}
	if m.sparrowOps[op] == nil {
		m.sparrowOps[op] = meth
	}
	return meth
}

// reachSparrow makes the definitions the facet's methods reach: their
// inputs, outputs and the details of their errors.
func (m *Model) reachSparrow(f *SparrowFacet) {
	r := m.r
	if f.Implements != nil {
		// The interface's definitions, with their ids, by name.
		for _, t := range f.Implements.Types {
			key := t.Name
			if t.Kind == schema.KindEnum {
				key = "enum:" + t.Name
			}
			f.byKey[key] = t
			f.names[t.Name] = true
		}
	}
	isBytes := func(t Type) bool { return t.Name == "Bytes" && isScalar(t) && !t.Optional }
	for _, svc := range f.Services {
		for _, meth := range svc.Methods {
			params, result := r.opSignature(meth.Op)
			op := meth.Op
			var stream *param
			for i, p := range params {
				if p.typ.IsStream() && stream == nil {
					stream = &params[i]
				}
			}
			if stream != nil && len(params) > 1 {
				for _, p := range params {
					if p.name != stream.name {
						m.errorf(p.site, "sparrow", "%s streams from the client, so %s has no place in its call", op.Name, p.name)
					}
				}
			}
			usedBytes := false
			switch {
			case len(params) == 0:
				meth.Input = builtinRef(schema.TypeUnit)
				if meth.Unwrap {
					m.errorf(meth.entry.Site, "sparrow", "%s takes no parameters, so its input is unit and there's nothing to unwrap", op.Name)
				}
			case stream != nil:
				meth.Input = wrapRef(schema.RefStream, m.sparrowRef(f, stream.typ.Elem()))
			case len(params) == 1 && meth.ByteStream && isBytes(params[0].typ):
				meth.Input, usedBytes = SparrowRef{Kind: schema.RefByteStream}, true
			case meth.Unwrap && len(params) == 1:
				p := params[0]
				t := p.typ
				if p.optional {
					t.Optional = true
				}
				meth.Input = m.sparrowRef(f, t)
			default:
				if meth.Unwrap {
					m.errorf(meth.entry.Site, "sparrow", "%s takes %d parameters, so unwrap has no single parameter to make its input: leave it out for an input struct", op.Name, len(params))
				}
				meth.InputType = m.sparrowInput(f, svc, meth, params)
				meth.Input = SparrowRef{Kind: schema.RefNamed, Type: meth.InputType}
			}
			switch {
			case meth.Notification:
				meth.Output = builtinRef(schema.TypeUnit)
			case result.IsStream():
				meth.Output = wrapRef(schema.RefStream, m.sparrowRef(f, result.Elem()))
			case result.Name == "" && len(result.Union) == 0, result.Name == "Null" && len(result.Union) == 0:
				meth.Output = builtinRef(schema.TypeUnit)
			case meth.ByteStream && isBytes(result):
				meth.Output, usedBytes = SparrowRef{Kind: schema.RefByteStream}, true
			default:
				meth.Output = m.sparrowRef(f, result)
			}
			if meth.ByteStream && !usedBytes {
				m.errorf(meth.entry.Site, "sparrow", "%s is a byte_stream method, but neither its one parameter nor its result is Bytes", op.Name)
			}
			for i := range meth.Errors {
				m.errorDetails(f, &meth.Errors[i])
			}
		}
	}
	for _, s := range f.Binding.StmtsOf("sparse") {
		if s.Target == nil {
			continue
		}
		if st := f.byKey[s.Target.Name]; st == nil || st.Kind != schema.KindStruct {
			m.errorf(s.Site(), "sparrow", "sparse(%s): %s %s has no struct %s", s.Target.Name, kindWord(f), f.Name, s.Target.Name)
		}
	}
	for t, te := range f.entries {
		if !te.used {
			m.errorf(te.node.Decl, "sparrow", "%s has an entry in %s %s, whose methods never reach it", t.Name, kindWord(f), f.Name)
		}
	}
}

func kindWord(f *SparrowFacet) string {
	if f.Interface {
		return "interface"
	}
	return "facet"
}

// errorDetails reaches what an error's details are: the member its code
// names, or else its struct when it has members.
func (m *Model) errorDetails(f *SparrowFacet, e *Error) {
	if s := f.codes[e.Node]; s != nil {
		if d := s.Rest.Get(1, "details"); d != nil {
			name := strings.TrimSpace(d.Syntax().Text())
			for _, mem := range m.r.members(e.Node, nil) {
				if mem.name == name {
					ref := m.sparrowRef(f, mem.typ)
					e.SparrowDetails, e.SparrowDetailsMember = &ref, name
					return
				}
			}
			m.errorf(s.Site(), "sparrow", "%s has no member %s to send as its details", e.Node.Name, name)
			return
		}
	}
	if len(m.r.members(e.Node, nil)) > 0 {
		ref := m.sparrowRef(f, Type{Decl: e.Node, Name: e.Node.Name, Text: e.Node.Name})
		e.SparrowDetails = &ref
	}
}

// sparrowInput makes a method's input struct from its parameters.
func (m *Model) sparrowInput(f *SparrowFacet, svc *SparrowService, meth *SparrowMethod, params []param) *SparrowType {
	name := Pascal(meth.Op.Name) + "Input"
	if f.names[name] {
		name = svc.Name + name
	}
	t := &SparrowType{Name: name, Kind: schema.KindStruct, Method: meth, Annotations: schema.Annotations{}}
	f.names[name] = true
	f.Types = append(f.Types, t)
	for i, p := range params {
		ft, opt := p.typ, p.optional
		if ft.Optional {
			ft.Optional, opt = false, true
		}
		t.Fields = append(t.Fields, &SparrowField{Tag: uint64(i), Name: f.name(p.name), Type: m.sparrowRef(f, ft), Optional: opt, Doc: p.doc})
	}
	return t
}

// sparrowRef maps a Heron type to a reference, making the definitions it
// reaches.
func (m *Model) sparrowRef(f *SparrowFacet, t Type) SparrowRef {
	fail := func(reason string) SparrowRef {
		if at := t.Site; at.N != nil && Own(&resolve.Node{Decl: at}) {
			m.errorf(at, "sparrow", "%s has no Sparrow form: %s", t.Text, reason)
		}
		return builtinRef(schema.TypeString)
	}
	if t.Optional {
		x := t
		x.Optional = false
		return wrapRef(schema.RefOptional, m.sparrowRef(f, x))
	}
	if len(t.Union) > 0 {
		var other []Type
		for _, u := range t.Union {
			if u.Name != "Null" {
				other = append(other, u)
			}
		}
		switch len(other) {
		case 0:
			return builtinRef(schema.TypeUnit)
		case 1:
			return wrapRef(schema.RefOptional, m.sparrowRef(f, other[0]))
		}
		return fail("a union expression other than T | Null")
	}
	switch t.Name {
	case "List", "Set":
		if len(t.Args) != 1 {
			return fail("a list needs its element type")
		}
		return wrapRef(schema.RefList, m.sparrowRef(f, t.Args[0]))
	case "Stream":
		return fail("a stream can only be a call's whole parameter or result")
	case "Map":
		if len(t.Args) != 2 {
			return fail("a map needs its key and value types")
		}
		k, v := m.sparrowRef(f, t.Args[0]), m.sparrowRef(f, t.Args[1])
		return SparrowRef{Kind: schema.RefMap, Key: &k, Elem: &v}
	}
	if isWellKnown(t) {
		switch t.Name {
		case "Null":
			return builtinRef(schema.TypeUnit)
		case "Timestamp":
			return builtinRef(schema.TypeTimestamp)
		case "Duration":
			// Milliseconds.
			return builtinRef(schema.TypeInt)
		case "Any":
			return builtinRef(schema.TypeDynamic)
		case "Object":
			k, v := builtinRef(schema.TypeString), builtinRef(schema.TypeDynamic)
			return SparrowRef{Kind: schema.RefMap, Key: &k, Elem: &v}
		}
	}
	if t.Decl != nil && t.Decl.Decl.File != nil && isStd(t.Decl) {
		switch {
		case t.Name == "Uuid" && t.Decl.Decl.File.ID.StdPackage() == "types":
			return builtinRef(schema.TypeUUID)
		case t.Name == "Symbol" && t.Decl.Decl.File.ID.StdPackage() == "sparrow":
			return builtinRef(schema.TypeSymbol)
		case t.Name == "ByteStream" && t.Decl.Decl.File.ID.StdPackage() == "sparrow":
			return SparrowRef{Kind: schema.RefByteStream}
		}
	}
	if isScalar(t) {
		switch t.Name {
		case "String", "Prose", "Decimal":
			// A decimal is exact only as its text, as "40.00".
			return builtinRef(schema.TypeString)
		case "Bool":
			return builtinRef(schema.TypeBool)
		case "Bytes":
			return builtinRef(schema.TypeBytes)
		case "Int":
			if t.Unsigned {
				return builtinRef(schema.TypeUint)
			}
			return builtinRef(schema.TypeInt)
		case "Float":
			if t.Bits == 32 {
				return builtinRef(schema.TypeFloat32)
			}
			return builtinRef(schema.TypeFloat64)
		}
	}
	if t.Decl != nil && t.Decl.Shape == resolve.ShapeSet && t.Decl.Value != nil && !isStd(t.Decl) && len(t.Args) == 0 {
		return SparrowRef{Kind: schema.RefNamed, Type: m.sparrowAlias(f, t.Decl)}
	}
	if t.Decl != nil && m.r.c.IsEnum(t.Decl) {
		return SparrowRef{Kind: schema.RefNamed, Type: m.sparrowEnum(f, t.Decl)}
	}
	if st := m.sparrowStruct(f, t); st != nil {
		return SparrowRef{Kind: schema.RefNamed, Type: st}
	}
	if t.Decl != nil && project.KindPath(m.r.c, t.Decl) == "types.interface" {
		return fail("an interface has no fields of its own to send")
	}
	return fail("it isn't a record, an enum, a union, an alias or a primitive type")
}

// entryFor returns a type's entry in the facet, checking its kind.
func (m *Model) entryFor(f *SparrowFacet, d *resolve.Node, kind string) *typeEntry {
	te := f.entries[d]
	if te == nil {
		return nil
	}
	te.used = true
	if te.kind != kind {
		m.errorf(te.node.ValueSite, "sparrow", "%s is a %s in Sparrow, not a %s", d.Name, kind, te.kind)
	}
	return te
}

// sparrowAlias is an alias definition, as `Problems = List(Problem)`.
func (m *Model) sparrowAlias(f *SparrowFacet, d *resolve.Node) *SparrowType {
	if st := f.byKey[d.Name]; st != nil {
		return st
	}
	st := &SparrowType{Name: d.Name, Node: d, Kind: schema.KindAlias, Doc: DocOf(d), Annotations: schema.Annotations{}}
	st.entry = m.entryFor(f, d, "alias")
	f.byKey[d.Name] = st
	f.names[d.Name] = true
	f.Types = append(f.Types, st)
	st.Target = m.sparrowRef(f, m.r.readTypeExpr(d.Value, d.ValueSite, nil))
	return st
}

// sparrowStruct is the struct or union a record, error or union is, made
// on first use.
func (m *Model) sparrowStruct(f *SparrowFacet, t Type) *SparrowType {
	d := t.Decl
	if d == nil || isScalar(t) || isWellKnown(t) {
		return nil
	}
	c := m.r.c
	kind := project.KindPath(c, d)
	if kind != "types.type" && kind != "types.union" && kind != "types.error" {
		return nil
	}
	name := m.messageName(t)
	if st := f.byKey[name]; st != nil {
		return st
	}
	st := &SparrowType{Name: name, Node: d, Kind: schema.KindStruct, Doc: DocOf(d), Annotations: schema.Annotations{}}
	if len(t.Args) > 0 {
		st.Node, st.generic = nil, d
	}
	f.byKey[name] = st
	f.names[name] = true
	f.Types = append(f.Types, st)
	st.Error = c.IsError(d)
	type part struct {
		name     string
		typ      Type
		optional bool
		doc      string
		node     *resolve.Node
	}
	var parts []part
	want := "struct"
	if kind == "types.union" {
		st.Kind = schema.KindUnion
		want = "union"
		for _, uv := range c.UnionVariants(d) {
			parts = append(parts, part{name: uv.Node.Name, typ: m.r.variantType(d, uv), doc: DocOf(uv.Node), node: uv.Node})
		}
	} else {
		st.Sparse = f.sparse[d]
		env := m.r.envFor(t)
		patch := d.Name == "Patch" && isStd(d) && len(t.Args) == 1
		src := d
		if patch && t.Args[0].Decl != nil {
			src = t.Args[0].Decl
			env = m.r.envFor(t.Args[0])
		}
		for _, mem := range m.r.members(src, env) {
			parts = append(parts, part{name: mem.name, typ: mem.typ, optional: mem.optional || patch, doc: mem.doc, node: mem.node})
		}
	}
	if len(t.Args) == 0 {
		st.entry = m.entryFor(f, d, want)
	}
	var tombs []tombstone
	if st.entry != nil {
		tombs = st.entry.tombs
	}
	names := map[string]bool{}
	for _, p := range parts {
		names[p.name] = true
	}
	placed := map[int]bool{}
	addTombs := func(after string) {
		for i, tb := range tombs {
			if placed[i] || tb.after != after {
				continue
			}
			placed[i] = true
			if names[tb.name] {
				m.errorf(tb.site, "sparrow", "%s still has %s: removed(…) keeps the slot of a field the contract no longer has", d.Name, tb.name)
				continue
			}
			ft, opt := tb.typ, tb.optional
			if ft.Optional && st.Kind == schema.KindStruct {
				ft.Optional, opt = false, true
			}
			st.Fields = append(st.Fields, &SparrowField{Tag: uint64(len(st.Fields)), Name: f.name(tb.name), Type: m.sparrowRef(f, ft), Optional: opt, Removed: true, Doc: tb.doc})
		}
	}
	addTombs("")
	for _, p := range parts {
		ft, opt := p.typ, p.optional
		if ft.Optional && st.Kind == schema.KindStruct {
			ft.Optional, opt = false, true
		}
		if st.Kind == schema.KindUnion {
			opt = false
		}
		st.Fields = append(st.Fields, &SparrowField{Tag: uint64(len(st.Fields)), Name: f.name(p.name), Type: m.sparrowRef(f, ft), Optional: opt, Node: p.node, Doc: p.doc, Deprecated: p.node != nil && isDeprecated(p.node)})
		addTombs(p.name)
	}
	for i, tb := range tombs {
		if !placed[i] {
			m.errorf(tb.site, "sparrow", "%s has no member %s to keep removed(%s) after", d.Name, tb.after, tb.name)
		}
	}
	return st
}

// sparrowEnum is an enum's definition, its values kind-0 sigils, made on
// first use.
func (m *Model) sparrowEnum(f *SparrowFacet, d *resolve.Node) *SparrowType {
	key := "enum:" + d.Name
	if st := f.byKey[key]; st != nil {
		return st
	}
	st := &SparrowType{Name: d.Name, Node: d, Kind: schema.KindEnum, Doc: DocOf(d), Annotations: schema.Annotations{}}
	st.entry = m.entryFor(f, d, "enum")
	f.byKey[key] = st
	f.names[d.Name] = true
	f.Types = append(f.Types, st)
	for _, v := range d.Children {
		if v.Name == "" {
			continue
		}
		st.Values = append(st.Values, &SparrowSigil{Name: d.Name + "." + f.name(v.Name), Kind: schema.SigilEnumValue, Node: v, id: -1})
	}
	return st
}

// doc writes a doc comment into annotations under the facet's doc_key,
// when it sets one and the comment isn't empty.
func (f *SparrowFacet) doc(a schema.Annotations, doc string) {
	if f.DocKey != "" && doc != "" {
		a[f.DocKey] = unescapeDoc(doc)
	}
}

// unescapeDoc is a doc comment as plain text: each backslash escape, as
// \< for a < the markup would read as a tag, written as the character it
// escapes.
func unescapeDoc(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if c := s[i]; c == '\\' && i+1 < len(s) && strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", s[i+1]) >= 0 {
			i++
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

// declOrder is a type's place in the order the tree declares types: its
// file's place in the tree, then its place in the file.
func (m *Model) declOrder(n *resolve.Node) (int, int, string) {
	if n == nil || n.Decl.File == nil {
		return 1 << 30, 0, ""
	}
	fi, ok := m.fileOrder[n.Decl.File.ID]
	if !ok {
		fi = len(m.fileOrder) + 1
	}
	s, _ := n.Decl.Span()
	return fi, s, string(n.Decl.File.ID)
}

// assembleSparrow gives the facet's definitions their ids in the order
// written and builds the facet or interface.
func (m *Model) assembleSparrow(f *SparrowFacet) {
	// Declared types in the order the tree declares them, a generic
	// type's instances by name after its place, then the input structs in
	// method order.
	var own []*SparrowType
	for _, t := range f.Types {
		if f.Implements != nil && f.Implements.typeNamed(t.Name) == t {
			continue
		}
		own = append(own, t)
	}
	type sortKey struct {
		input     bool
		file, off int
		id        string
	}
	keyOf := func(t *SparrowType) sortKey {
		if t.Method != nil {
			return sortKey{input: true}
		}
		d := t.Node
		if d == nil {
			d = t.generic
		}
		a, b, c := m.declOrder(d)
		return sortKey{file: a, off: b, id: c + "\x00" + t.Name}
	}
	sort.SliceStable(own, func(i, j int) bool {
		a, b := keyOf(own[i]), keyOf(own[j])
		switch {
		case a.input != b.input:
			return !a.input
		case a.input:
			return false
		case a.file != b.file:
			return a.file < b.file
		case a.off != b.off:
			return a.off < b.off
		}
		return a.id < b.id
	})
	b := schema.NewBuilder(f.Name, f.Version)
	if f.Implements != nil {
		if err := b.Implement(f.Implements.IfaceDef); err != nil {
			m.errorf(f.node.Decl, "sparrow", "facet %s can't implement %s: %v", f.Name, f.Implements.Name, err)
			return
		}
	}
	// A type or sigil removed at the top level keeps the id the released
	// version gave it.
	for _, s := range f.removed {
		n := s.Args.String(0, "name")
		space, id, ok := f.Released.idOf(n)
		if !ok {
			v := "no released version of facet " + f.Name
			if f.Released != nil {
				v = "the released " + f.Released.Version
			}
			m.errorf(s.Site(), "sparrow", "%s has no type or sigil %s: removed(…) at a facet's top level keeps the slot of one sparrow.lock records", v, n)
			continue
		}
		b.Remove(space, id)
	}
	for _, t := range own {
		var def *schema.TypeDef
		id := int64(-1)
		if t.entry != nil {
			id = t.entry.id
			for k, v := range t.entry.anns {
				t.Annotations[k] = v
			}
		}
		if f.Interface && id < 0 && t.Method == nil {
			m.errorf(f.node.Decl, "sparrow-id", "interface %s reaches %s, which has no id: write %s = %s(N) in its body", f.Name, t.Name, t.Name, t.Kind)
		}
		switch {
		case t.Kind == schema.KindEnum:
			var values []string
			for _, v := range t.Values {
				values = append(values, strings.TrimPrefix(v.Name, t.Name+"."))
			}
			if f.Interface && id >= 0 {
				var sigils []uint64
				for _, s := range t.entry.sigils {
					sigils = append(sigils, uint64(s))
				}
				if len(sigils) != len(values) {
					m.errorf(t.entry.node.ValueSite, "sparrow-id", "%s has %d values, so its entry writes %d sigils, as sigils = [64, 65]", t.Name, len(values), len(values))
				}
				def = b.EnumAt(uint64(id), t.Name, values, sigils)
			} else {
				def = b.Enum(t.Name, values...)
			}
			for i, v := range t.Values {
				if i < len(def.Values) {
					v.ID = def.Values[i]
					if v.Node != nil {
						f.doc(b.SigilAnnotations(v.ID), DocOf(v.Node))
					}
				}
			}
		case f.Interface && id >= 0:
			def = b.TypeAt(uint64(id), t.Kind, t.Name)
		default:
			def = b.Type(t.Kind, t.Name)
		}
		if t.Sparse {
			def.Flags |= schema.StructSparse
		}
		f.doc(def.Annotations, t.Doc)
		for k, v := range t.Annotations {
			def.Annotations[k] = v
		}
		t.ID, t.def = def.ID, def
	}
	for _, t := range own {
		switch t.Kind {
		case schema.KindStruct, schema.KindUnion:
			for _, x := range t.Fields {
				var fl uint64
				if x.Optional {
					fl |= schema.FieldOptional
				}
				if x.Deprecated {
					fl |= schema.FieldDeprecated
				}
				if x.Removed {
					fl |= schema.FieldRemoved
				}
				f.doc(t.def.AddFieldAt(x.Tag, x.Name, x.Type.Ref(), fl).Annotations, x.Doc)
			}
		case schema.KindAlias:
			t.def.Target = t.Target.Ref()
		case schema.KindEnum:
		}
	}
	// Error sigils in the order the facet's statements give them, then
	// its symbols.
	var errs, syms []*SparrowSigil
	for _, s := range f.Binding.Stmts {
		if s.Kind == "sigil" && s.Target != nil && f.sigils[s.Target] != nil && f.sigils[s.Target].stmt == s {
			errs = append(errs, f.sigils[s.Target])
		}
	}
	for _, s := range f.Sigils {
		if s.Kind == schema.SigilSymbol {
			syms = append(syms, s)
		}
	}
	for _, s := range append(append([]*SparrowSigil{}, errs...), syms...) {
		var sg *schema.Sigil
		switch {
		case f.Interface && s.id >= 0:
			sg = b.SigilAt(uint64(s.id), s.Name, s.Kind)
		case f.Interface:
			m.errorf(s.stmt.Site(), "sparrow-id", "sigil %s has no id: an interface writes every id", s.Name)
			continue
		case s.Kind == schema.SigilSymbol:
			sg = b.Symbol(s.Name)
		default:
			sg = b.ErrorCode(s.Name)
		}
		s.ID = sg.ID
	}
	var sigils []*SparrowSigil
	for _, t := range own {
		sigils = append(sigils, t.Values...)
	}
	f.Sigils = append(append(sigils, errs...), syms...)
	for k, v := range f.Annotations {
		b.Annotate(k, v)
	}
	for _, svc := range f.Services {
		var sb *schema.ServiceBuilder
		if svc.hasID {
			sb = b.ServiceAt(svc.ID, svc.Name)
		} else {
			sb = b.Service(svc.Name)
		}
		svc.ID = sb.ID()
		f.doc(sb.Annotations(), svc.Doc)
		for k, v := range svc.Annotations {
			sb.Annotate(k, v)
		}
		for _, sl := range svc.slots {
			if sl.meth == nil {
				sb.RemoveMethod()
				continue
			}
			me := sl.meth
			var fl uint64
			if me.Idempotent {
				fl |= schema.MethodIdempotent
			}
			if me.Shared {
				fl |= schema.MethodShared
			}
			if me.Notification {
				fl |= schema.MethodNotification
			}
			var bm *schema.Method
			if me.hasID {
				bm = sb.MethodAt(me.ID, me.Name, me.Input.Ref(), me.Output.Ref(), fl)
			} else {
				bm = sb.Method(me.Name, me.Input.Ref(), me.Output.Ref(), fl)
			}
			me.ID = bm.ID
			bm.Errors = me.ErrorSigils()
			f.doc(bm.Annotations, DocOf(me.Op))
			for k, v := range f.MethodAnnotations {
				bm.Annotations[k] = v
			}
			for k, v := range me.Annotations {
				bm.Annotations[k] = v
			}
		}
	}
	if f.Implements != nil {
		// The interface's services, with every method annotation the
		// facet gives.
		var taken []*SparrowService
		for _, isvc := range f.Implements.Services {
			if sb := b.LookupService(isvc.Name); sb != nil {
				for _, bm := range sb.Methods() {
					for k, v := range f.MethodAnnotations {
						bm.Annotations[k] = v
					}
				}
			}
			cp := *isvc
			cp.Facet = f
			cp.Methods = nil
			for _, me := range isvc.Methods {
				x := *me
				x.Service = &cp
				cp.Methods = append(cp.Methods, &x)
			}
			taken = append(taken, &cp)
		}
		f.Services = append(taken, f.Services...)
		f.Types = append(append([]*SparrowType{}, f.Implements.Types...), own...)
		f.Sigils = append(append([]*SparrowSigil{}, f.Implements.Sigils...), f.Sigils...)
	} else {
		f.Types = own
	}
	sort.SliceStable(f.Types, func(i, j int) bool { return f.Types[i].ID < f.Types[j].ID })
	if m.reported(f) {
		return
	}
	if f.Interface {
		def, err := b.BuildInterface()
		if err != nil {
			m.errorf(f.node.Decl, "sparrow", "interface %s isn't a valid Sparrow interface: %v", f.Name, err)
			return
		}
		h, err := def.Hash()
		if err != nil {
			m.errorf(f.node.Decl, "sparrow", "interface %s can't be hashed: %v", f.Name, err)
			return
		}
		f.IfaceDef, f.Hash = def, h
		m.flagsFrom(f, def.Services)
		return
	}
	def, err := b.Build()
	if err != nil {
		m.errorf(f.node.Decl, "sparrow", "facet %s isn't a valid Sparrow facet: %v", f.Name, err)
		return
	}
	f.Def = def
	f.Retired = def.Retired
	m.flagsFrom(f, def.Services)
}

// reported reports whether reading the facet reported an error, so it
// isn't built.
func (m *Model) reported(f *SparrowFacet) bool {
	if f.node.Decl.File == nil {
		return false
	}
	s, e := f.node.Decl.Span()
	for _, d := range m.Diags {
		if d.Severity == diag.Error && d.File == string(f.node.Decl.File.ID) && d.Start >= s && d.End <= e {
			return true
		}
	}
	return false
}

// flagsFrom copies the flags the Builder derived to the methods.
func (m *Model) flagsFrom(f *SparrowFacet, svcs []schema.Service) {
	for _, s := range f.Services {
		for _, me := range s.Methods {
			for _, bs := range svcs {
				for _, bm := range bs.Methods {
					if bm.ID == me.ID {
						me.flags = bm.Flags
					}
				}
			}
		}
	}
}

// typeNamed returns the facet's type with a name, or nil.
func (f *SparrowFacet) typeNamed(name string) *SparrowType {
	for _, t := range f.Types {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// finishSparrow gives the facets their ids, from 16 in the order they're
// declared, hashes them, and compares them with their released versions.
func (m *Model) finishSparrow() {
	next := schema.FirstFreeFacet
	for _, f := range m.Facets {
		f.ID = next
		next++
		if f.Def == nil {
			continue
		}
		f.Def.ID = f.ID
		h, err := f.Def.Hash()
		if err != nil {
			m.errorf(f.node.Decl, "sparrow", "facet %s can't be hashed: %v", f.Name, err)
			f.Def = nil
			continue
		}
		f.Hash = h
	}
	for _, f := range m.Facets {
		m.releaseLints(f)
	}
}

// isDeprecated reports a member flagged <deprecated> (std/spec), or
// carrying a @deprecated annotation.
func isDeprecated(n *resolve.Node) bool {
	if n.Decl.N != nil && n.Decl.N.Kind == syntax.Declare {
		for _, t := range (ast.Declare{N: n.Decl.N}).Flags().Idents() {
			if t.Text == "deprecated" {
				return true
			}
		}
	}
	for _, s := range n.Annotations {
		if s.N == nil || s.N.Kind != syntax.Annotation {
			continue
		}
		segs := resolve.PathSegs(ast.Annotation{N: s.N}.Path().N)
		if last(segs) == "deprecated" {
			return true
		}
	}
	return false
}

// SparrowSchema is the tree's facets as one Sparrow schema, named after
// its first facet; nil when the tree binds none or one isn't valid.
func (m *Model) SparrowSchema() *schema.Schema {
	if len(m.Facets) == 0 {
		return nil
	}
	s := &schema.Schema{Format: schema.Format, Name: m.Facets[0].Name, Version: m.Facets[0].Version, Annotations: schema.Annotations{}}
	for _, f := range m.Facets {
		if f.Def == nil {
			return nil
		}
		s.Facets = append(s.Facets, *f.Def)
	}
	return s.Canonical()
}

// GatewayPath is the path Sparrow's HTTP gateway takes a call of the
// method at: the facet's gateway path, its name and the method's, with the
// service's name before it where the facet has more than one. Empty when
// the facet has no gateway or the method a byte stream, which the gateway
// doesn't carry.
func (m *SparrowMethod) GatewayPath() string {
	f := m.Service.Facet
	if f.Gateway == "" || m.ByteStream {
		return ""
	}
	name := m.Name
	if len(f.Services) > 1 {
		name = m.Service.Name + "." + m.Name
	}
	return strings.TrimRight(f.Gateway, "/") + "/" + f.Name + "/" + name
}

// SparrowCode is a core status code's number by its name, as not_found.
func SparrowCode(name string) (uint64, bool) {
	c, ok := schema.StatusByName(name)
	return c.Code, ok
}
