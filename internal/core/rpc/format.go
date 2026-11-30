package rpc

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/jsonnames"
	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// FormatSet is every format of a tree, as `wire: format(cbor.codec,
// Message)`, each with the types it reaches written as CDDL rules, and
// what's wrong with them and with the encoding statements and annotations
// around them.
type FormatSet struct {
	Formats []*Format
	Diags   diag.List
	// owner is the format whose body declares a type.
	owner    map[*resolve.Node]*Format
	byNode   map[*resolve.Node]*Format
	r        *reader
	reported map[string]bool
}

// Format is one format: its encoding, its roots, what its statements say
// and the rules its CDDL is made of.
type Format struct {
	Node *resolve.Node
	Name string
	// Codec is the encoding it's written in, as cbor.codec, and Encoding
	// the name of the package that declares it, as "cbor"; "" when its
	// argument doesn't resolve.
	Codec    *resolve.Node
	Encoding string
	Roots    []Type
	// Stmts are its body's statements, as cbor.deterministic().
	Stmts []*bind.Stmt
	// Case is how its map records' member names become keys: "camel" or
	// "", as written.
	Case string
	// Deterministic is cbor.deterministic().
	Deterministic bool
	// Arrays are the contract types cbor.as_array(…) writes as arrays.
	Arrays map[*resolve.Node]bool
	// JSON are the names std/json's statements give.
	JSON jsonnames.Names
	// Rules are the named types it reaches as CDDL rules, its roots first,
	// then breadth first in the order they're reached.
	Rules []*Rule

	set     *FormatSet
	byName  map[string]*Rule
	queue   []*Rule
	floated bool
	path    []string
}

// Rule is one named type of a format, written as a CDDL rule.
type Rule struct {
	Name string
	Type Type
	// Node is the type's declaration, or nil for a generic type's instance.
	Node *resolve.Node
	Body string
}

// FormatOf returns the format a node is, or nil.
func (s *FormatSet) FormatOf(n *resolve.Node) *Format { return s.byNode[n] }

// Owner returns the format whose body declares a type, or nil.
func (s *FormatSet) Owner(n *resolve.Node) *Format { return s.owner[n] }

// Reaching returns the formats a type is a root of or reaches.
func (s *FormatSet) Reaching(n *resolve.Node) []*Format {
	var out []*Format
	for _, f := range s.Formats {
		for _, r := range f.Rules {
			if r.Node == n {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// Formats reads every format of the tree's own and checks it.
func Formats(t *resolve.Tree, c *types.Checker) *FormatSet {
	s := &FormatSet{owner: map[*resolve.Node]*Format{}, byNode: map[*resolve.Node]*Format{}, r: &reader{c: c}, reported: map[string]bool{}}
	project.Own(t, func(n *resolve.Node) bool {
		if bind.IsFormat(c, n) {
			f := s.read(n)
			s.Formats = append(s.Formats, f)
			s.byNode[n] = f
			return false
		}
		return true
	})
	for _, f := range s.Formats {
		f.build()
	}
	s.statements(t, c)
	s.annotations(t, c)
	s.Diags = s.Diags.Sort()
	return s
}

func (s *FormatSet) errorf(at resolve.Site, code, format string, args ...any) {
	start, end := at.Span()
	file := ""
	if at.File != nil {
		file = string(at.File.ID)
	}
	key := fmt.Sprintf("%s:%d:%d:%s", file, start, end, code)
	if s.reported[key] {
		return
	}
	s.reported[key] = true
	s.Diags.Errorf(file, start, end, code, format, args...)
}

func (s *FormatSet) read(n *resolve.Node) *Format {
	c := s.r.c
	f := &Format{Node: n, Name: n.Name, set: s, Arrays: map[*resolve.Node]bool{}, byName: map[string]*Rule{}}
	site := n.Decl
	if n.Body != nil {
		site.Scope = n.Body
	}
	args := project.KindArgs(n)
	for i, a := range args.Args() {
		var e ast.Expr
		switch a := a.(type) {
		case ast.PositionalArg:
			e = a.Expr()
		case ast.NamedArg:
			if a.Ident() == nil {
				continue
			}
			if a.Ident().Text == "encoding" {
				i = 0
			}
			e = a.Expr()
		}
		if i == 0 {
			if d := project.RefTarget(c, e.Syntax(), site); d != nil {
				f.Codec = d
				if d.Parent != nil {
					f.Encoding = d.Parent.Name
				}
			}
			continue
		}
		exprs := []ast.Expr{e}
		if arr, ok := e.(ast.ArrayExpr); ok {
			exprs = arr.Exprs()
		}
		for _, x := range exprs {
			f.Roots = append(f.Roots, s.r.readTypeExpr(x, site, nil))
		}
	}
	for _, ch := range n.Children {
		if ch.Name != "" && (c.IsType(ch) || ch.Shape == resolve.ShapeSet) {
			s.owner[ch] = f
		}
	}
	f.Stmts = bind.Stmts(c, n)
	for _, st := range f.Stmts {
		if !st.Func || st.Pkg != "cbor" {
			continue
		}
		switch st.Kind {
		case "keys":
			if bind.Variant(st.Args.Get(0, "case")) == jsonnames.Camel {
				f.Case = jsonnames.Camel
			}
		case "deterministic":
			f.Deterministic = true
		case "as_array":
			if st.Target != nil {
				f.Arrays[st.Target] = true
			}
		}
	}
	f.JSON = jsonnames.Read(f.Stmts)
	if f.Encoding == "json" {
		f.Case = f.JSON.Case
	}
	return f
}

// cbor reports whether the format is written in CBOR; anything else is
// written as JSON writes it.
func (f *Format) cbor() bool { return f.Encoding != "json" }

func (f *Format) build() {
	for _, t := range f.Roots {
		f.ref(t)
	}
	for len(f.queue) > 0 {
		r := f.queue[0]
		f.queue = f.queue[1:]
		f.path = []string{r.Name}
		r.Body = f.body(r)
	}
}

// named reports whether a type is written as a rule of its own: a type,
// union, enum or error declared in a tree, or an alias.
func (f *Format) named(t Type) bool {
	d := t.Decl
	if d == nil || resolveBuiltin(d) || len(t.Union) > 0 {
		return false
	}
	if isStd(d) {
		return t.Name == "Result"
	}
	if isAlias(d) {
		return true
	}
	switch project.KindPath(f.set.r.c, d) {
	case "types.type", "types.union", "types.enum", "types.error":
		return true
	}
	return false
}

// isAlias reports whether a node is an alias, as `Problems = List(Problem)`.
func isAlias(d *resolve.Node) bool {
	return d.Shape == resolve.ShapeSet && d.Value != nil
}

func (f *Format) ruleName(t Type) string {
	if len(t.Args) > 0 {
		return (*Model)(nil).messageName(t)
	}
	return t.Decl.Name
}

func (f *Format) fail(t Type, reason string) string {
	at := t.Site
	if at.N == nil || !Own(&resolve.Node{Decl: at}) {
		at = f.Node.Decl
	}
	text := t.Text
	if text == "" {
		text = t.Name
	}
	f.set.errorf(at, "format", "%s has no form in %s, which %s is written in: %s", text, f.codecName(), f.Name, reason)
	return "any"
}

func (f *Format) codecName() string {
	if f.Encoding == "" {
		return "its encoding"
	}
	return f.Encoding + ".codec"
}

// ref is the CDDL a type is written as where it's used: a rule's name,
// a prelude type, or a collection of them.
func (f *Format) ref(t Type) string {
	if t.Optional {
		x := t
		x.Optional = false
		return f.ref(x) + " / null"
	}
	if len(t.Union) > 0 {
		f.untagged(t, t.Text, t.Union)
		var parts []string
		for _, u := range t.Union {
			parts = append(parts, f.ref(u))
		}
		return strings.Join(parts, " / ")
	}
	if f.named(t) {
		name := f.ruleName(t)
		if _, ok := f.byName[name]; !ok {
			r := &Rule{Name: name, Type: t, Node: t.Decl}
			if len(t.Args) > 0 {
				r.Node = nil
			}
			f.byName[name] = r
			f.Rules = append(f.Rules, r)
			f.queue = append(f.queue, r)
		}
		return name
	}
	switch t.Name {
	case "List", "Set":
		if len(t.Args) != 1 {
			return f.fail(t, "a list needs its element type")
		}
		return "[* " + f.ref(t.Args[0]) + "]"
	case "Map":
		if len(t.Args) != 2 {
			return f.fail(t, "a map needs its key and value types")
		}
		k := f.ref(t.Args[0])
		if !f.cbor() && !textKey(t.Args[0], f.set.r.c) {
			return f.fail(t, "a JSON object's keys are texts")
		}
		if len(t.Args[0].Union) > 0 {
			k = "(" + k + ")"
		}
		return "{ * " + k + " => " + f.ref(t.Args[1]) + " }"
	case "Stream":
		return f.fail(t, "a stream is only ever a call's parameter or result")
	case "Patch":
		return f.fail(t, "write the type with its members optional")
	case "Literal":
		if len(t.Args) == 1 {
			return literal(t.Args[0])
		}
		return f.fail(t, "a literal needs its value")
	}
	if t.Decl == nil && t.Name == "Int" {
		// u64 and the other sized aliases read as Int with their size.
		if t.Unsigned {
			return "uint"
		}
		return "int"
	}
	if t.Decl == nil && t.Name == "Float" {
		return f.float(t)
	}
	if t.Decl == nil {
		return "any" // unresolved, reported where it's written
	}
	if isScalar(t) || isWellKnown(t) || resolveBuiltin(t.Decl) || isStd(t.Decl) {
		switch t.Name {
		case "String", "Prose", "Decimal":
			return "tstr"
		case "Bool":
			return "bool"
		case "Bytes":
			if f.cbor() {
				return "bstr"
			}
			return "tstr"
		case "Int":
			if t.Unsigned {
				return "uint"
			}
			return "int"
		case "Float":
			return f.float(t)
		case "Null":
			return "null"
		case "Any":
			return "any"
		case "Object":
			return "{ * tstr => any }"
		case "Timestamp":
			if f.cbor() {
				return "#6.1(int)"
			}
			return "tstr"
		case "Uuid":
			if f.cbor() {
				return "#6.37(bstr)"
			}
			return "tstr"
		case "Duration":
			// Milliseconds, as Sparrow writes a duration.
			return "int"
		case "Money":
			// The amount and currency as text, as "40.00 EUR".
			return "tstr"
		}
	}
	if project.KindPath(f.set.r.c, t.Decl) == "types.interface" {
		return f.fail(t, "an interface has no members of its own to write")
	}
	return f.fail(t, "it isn't a record, an enum, a union or a primitive type")
}

func (f *Format) float(t Type) string {
	if f.Deterministic && !f.floated {
		f.floated = true
		at := t.Site
		if at.N == nil || !Own(&resolve.Node{Decl: at}) {
			at = f.Node.Decl
		}
		f.set.errorf(at, "format", "%s is deterministic and reaches a Float in %s: deterministic CBOR has no floats (RFC 8949, 4.2.1)", f.Name, strings.Join(f.path, "."))
	}
	switch t.Bits {
	case 32:
		return "float32"
	case 64:
		return "float64"
	}
	return "float"
}

// textKey reports whether a map's key type is written as a text in JSON.
func textKey(t Type, c *types.Checker) bool {
	if len(t.Union) > 0 {
		for _, u := range t.Union {
			if !textKey(u, c) {
				return false
			}
		}
		return true
	}
	switch t.Name {
	case "String", "Uuid":
		return true
	}
	return t.Decl != nil && c.IsEnum(t.Decl)
}

// literal writes a Literal's value as CDDL: a text quoted, a number or a
// Bool as written.
func literal(v Type) string {
	if v.Site.N != nil {
		if s, ok := resolve.StringValue(v.Site.N); ok {
			return strconv.Quote(s)
		}
	}
	return strings.TrimSpace(v.Text)
}

// body is the right-hand side of a named type's rule.
func (f *Format) body(r *Rule) string {
	c := f.set.r.c
	t := r.Type
	d := t.Decl
	if isAlias(d) {
		site := d.ValueSite
		return f.ref(f.set.r.readTypeExpr(d.Value, site, f.set.r.envFor(t)))
	}
	switch project.KindPath(c, d) {
	case "types.enum":
		return f.enum(d)
	case "types.union":
		return f.union(d, t)
	}
	return f.record(r)
}

func (f *Format) enum(d *resolve.Node) string {
	var parts []string
	i := 0
	if names := constantNames(d); len(names) > 0 {
		for _, n := range names {
			parts = append(parts, f.enumValue(n, i))
			i++
		}
	} else {
		for _, ch := range d.Children {
			if ch.Name == "" || ch.Decl.N == nil || ch.Shape == resolve.ShapeSet {
				continue
			}
			parts = append(parts, f.enumValue(ch.Name, i))
			i++
		}
	}
	if !f.cbor() {
		return strings.Join(parts, " / ")
	}
	return "&(" + strings.Join(parts, ", ") + ")"
}

func (f *Format) enumValue(name string, i int) string {
	if !f.cbor() {
		return strconv.Quote(name)
	}
	return cddlKey(name) + ": " + strconv.Itoa(i)
}

// constantNames are the names of an enum of constants, as the values of
// `enum("pending", "confirmed")` or the names of `enum(low = 1)`.
func constantNames(d *resolve.Node) []string {
	var out []string
	for _, a := range types.DeclArgs(d) {
		switch a := a.(type) {
		case ast.PositionalArg:
			if v, ok := resolve.StringValue(a.Expr().Syntax()); ok {
				out = append(out, v)
			} else {
				out = append(out, strings.TrimSpace(a.Expr().Syntax().Text()))
			}
		case ast.NamedArg:
			if a.Ident() != nil {
				out = append(out, a.Ident().Text)
			}
		}
	}
	return out
}

func (f *Format) union(d *resolve.Node, t Type) string {
	c := f.set.r.c
	vs := c.UnionVariants(d)
	var alts []Type
	for _, v := range vs {
		alts = append(alts, f.set.r.variantType(d, v))
	}
	if !c.UnionTagged(d) {
		f.untagged(Type{Text: d.Name, Site: d.Decl, Decl: d}, d.Name, alts)
		var parts []string
		for _, a := range alts {
			parts = append(parts, f.ref(a))
		}
		return strings.Join(parts, " / ")
	}
	var parts []string
	for i, a := range alts {
		if f.cbor() {
			parts = append(parts, fmt.Sprintf("[%d, %s]", i, f.ref(a)))
			continue
		}
		parts = append(parts, fmt.Sprintf("{ %s: %s }", cddlKey(f.JSON.Member(vs[i].Node)), f.ref(a)))
	}
	return strings.Join(parts, " / ")
}

// array reports whether a record is written as an array.
func (f *Format) array(d *resolve.Node) bool {
	if !f.cbor() {
		return false
	}
	if f.Arrays[d] {
		return true
	}
	return find(f.set.r.annsOf(d), "cbor", "array") != nil
}

func (f *Format) record(r *Rule) string {
	t := r.Type
	d := t.Decl
	ms := f.set.r.members(d, f.set.r.envFor(t))
	if f.array(d) {
		var parts []string
		for _, m := range ms {
			f.path = append(f.path[:1], m.name)
			if m.typ.Name == "Literal" && len(m.typ.Args) == 1 {
				parts = append(parts, literal(m.typ.Args[0]))
				continue
			}
			x := m.typ
			x.Optional = x.Optional || m.optional
			parts = append(parts, m.name+": "+f.ref(x))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	keys := f.keys(d, ms)
	var parts []string
	for i, m := range ms {
		f.path = append(f.path[:1], m.name)
		x := m.typ
		var v string
		switch {
		case m.typ.Name == "Literal" && len(m.typ.Args) == 1:
			v = literal(m.typ.Args[0])
		case m.typ.Optional:
			y := x
			y.Optional = false
			v = f.ref(y)
		default:
			v = f.ref(x)
		}
		p := keys[i] + ": " + v
		if m.optional || m.typ.Optional {
			// The key is left out, rather than the value null.
			p = "? " + keys[i] + ": " + v
		}
		parts = append(parts, p)
	}
	line := r.Name + " = { " + strings.Join(parts, ", ") + " }"
	if len(parts) == 0 {
		return "{}"
	}
	if len(line) <= 72 {
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	return "{\n  " + strings.Join(parts, ",\n  ") + ",\n}"
}

// keys are the keys of a map record's members: @cbor.key where a member
// has one, else its name in the format's case. They're checked to be
// unique and of one type.
func (f *Format) keys(d *resolve.Node, ms []member) []string {
	out := make([]string, len(ms))
	explicit := false
	type seen struct {
		name string
		site resolve.Site
	}
	byKey := map[string]seen{}
	ints, texts := 0, 0
	var sites []resolve.Site
	for i, m := range ms {
		site := m.node.Decl
		if !f.cbor() {
			out[i] = cddlKey(f.JSON.Member(m.node))
			continue
		}
		if a := find(f.set.r.annsOf(m.node), "cbor", "key"); a != nil {
			explicit = true
			site = a.site
			e := a.arg(0, "key")
			if s, ok := resolve.StringValue(e.Syntax()); ok {
				out[i] = cddlKey(s)
				texts++
			} else if e != nil {
				out[i] = strings.TrimSpace(e.Syntax().Text())
				ints++
			}
		} else {
			out[i] = cddlKey(jsonnames.Apply(m.name, f.Case))
			texts++
		}
		sites = append(sites, site)
		if prev, ok := byKey[out[i]]; ok && Own(m.node) {
			f.set.errorf(site, "cbor-key", "%s and %s of %s have the key %s: keys are unique in a record", prev.name, m.name, d.Name, out[i])
		} else {
			byKey[out[i]] = seen{m.name, site}
		}
	}
	if explicit && ints > 0 && texts > 0 && Own(d) {
		f.set.errorf(d.Decl, "cbor-key", "%s mixes integer and text keys: give every member an integer @cbor.key, or none", d.Name)
	}
	_ = sites
	return out
}

var cddlBareword = regexp.MustCompile(`^[A-Za-z@_$]([A-Za-z0-9@_$.-]*[A-Za-z0-9@_$])?$`)

// cddlKey writes a text key: bare where CDDL allows it, else quoted.
func cddlKey(s string) string {
	if cddlBareword.MatchString(s) {
		return s
	}
	return strconv.Quote(s)
}

// shape is what tells a value apart from others in an untagged union:
// its CBOR or JSON type, and for arrays and maps, the literals it holds by
// position or key, its fixed length and its required keys.
type shape struct {
	class    string
	lits     map[string]string
	length   int // an array's length when nothing in it is optional, else -1
	required map[string]bool
	keys     map[string]bool
}

func (f *Format) shapeOf(t Type, depth int) []shape {
	if t.Optional {
		x := t
		x.Optional = false
		return append(f.shapeOf(x, depth), shape{class: "null"})
	}
	if len(t.Union) > 0 {
		var out []shape
		for _, u := range t.Union {
			out = append(out, f.shapeOf(u, depth+1)...)
		}
		return out
	}
	c := f.set.r.c
	if depth > 6 {
		return []shape{{class: "any"}}
	}
	if t.Decl != nil && isAlias(t.Decl) && !isStd(t.Decl) {
		return f.shapeOf(f.set.r.readTypeExpr(t.Decl.Value, t.Decl.ValueSite, f.set.r.envFor(t)), depth+1)
	}
	switch t.Name {
	case "List", "Set":
		return []shape{{class: "array", length: -1}}
	case "Map", "Object":
		return []shape{{class: "map"}}
	case "Literal":
		if len(t.Args) == 1 {
			v := literal(t.Args[0])
			return []shape{{class: literalClass(v), lits: map[string]string{"": v}}}
		}
	case "String", "Prose", "Decimal":
		return []shape{{class: "text"}}
	case "Bool":
		return []shape{{class: "bool"}}
	case "Bytes":
		if f.cbor() {
			return []shape{{class: "bytes"}}
		}
		return []shape{{class: "text"}}
	case "Int":
		return []shape{{class: "int"}}
	case "Float":
		if f.cbor() {
			return []shape{{class: "float"}}
		}
		return []shape{{class: "int"}}
	case "Null":
		return []shape{{class: "null"}}
	case "Any":
		return []shape{{class: "any"}}
	case "Timestamp", "Uuid":
		if f.cbor() {
			return []shape{{class: "tag:" + t.Name}}
		}
		return []shape{{class: "text"}}
	}
	d := t.Decl
	if d == nil {
		return []shape{{class: "any"}}
	}
	switch project.KindPath(c, d) {
	case "types.enum":
		if f.cbor() {
			return []shape{{class: "int"}}
		}
		return []shape{{class: "text"}}
	case "types.union":
		vs := c.UnionVariants(d)
		if c.UnionTagged(d) {
			if f.cbor() {
				return []shape{{class: "array", length: 2}}
			}
			return []shape{{class: "map"}}
		}
		var out []shape
		for _, v := range vs {
			out = append(out, f.shapeOf(f.set.r.variantType(d, v), depth+1)...)
		}
		return out
	case "types.type", "types.error":
		ms := f.set.r.members(d, f.set.r.envFor(t))
		s := shape{lits: map[string]string{}, required: map[string]bool{}, keys: map[string]bool{}}
		if f.array(d) {
			s.class, s.length = "array", len(ms)
			for i, m := range ms {
				if m.optional || m.typ.Optional {
					s.length = -1
				}
				if m.typ.Name == "Literal" && len(m.typ.Args) == 1 {
					s.lits[strconv.Itoa(i)] = literal(m.typ.Args[0])
				}
			}
			return []shape{s}
		}
		s.class = "map"
		keys := f.keys(d, ms)
		for i, m := range ms {
			s.keys[keys[i]] = true
			if !m.optional && !m.typ.Optional {
				s.required[keys[i]] = true
			}
			if m.typ.Name == "Literal" && len(m.typ.Args) == 1 {
				s.lits[keys[i]] = literal(m.typ.Args[0])
			}
		}
		return []shape{s}
	}
	return []shape{{class: "any"}}
}

func literalClass(v string) string {
	switch {
	case strings.HasPrefix(v, `"`):
		return "text"
	case v == "true" || v == "false":
		return "bool"
	case strings.ContainsAny(v, ".eE") && !strings.HasPrefix(v, "0x"):
		return "float"
	}
	return "int"
}

// apart reports whether two shapes can always be told apart.
func apart(a, b shape) bool {
	if a.class == "any" || b.class == "any" {
		return false
	}
	if a.class != b.class {
		return true
	}
	if v, ok := a.lits[""]; ok {
		if w, ok := b.lits[""]; ok {
			return v != w
		}
		return false
	}
	for k, v := range a.lits {
		if w, ok := b.lits[k]; ok && v != w {
			return true
		}
	}
	switch a.class {
	case "array":
		return a.length >= 0 && b.length >= 0 && a.length != b.length
	case "map":
		for k := range a.required {
			if b.keys != nil && !b.keys[k] {
				return true
			}
		}
		for k := range b.required {
			if a.keys != nil && !a.keys[k] {
				return true
			}
		}
	}
	return false
}

// untagged reports an untagged union whose variants can't be told apart
// by their shape or a Literal. `Any | Null` is any value, null included,
// and stands as it is.
func (f *Format) untagged(u Type, name string, alts []Type) {
	type variant struct {
		t      Type
		shapes []shape
	}
	var vs []variant
	anyNull := 0
	for _, a := range alts {
		if a.Name == "Any" || a.Name == "Null" {
			anyNull++
		}
		vs = append(vs, variant{a, f.shapeOf(a, 0)})
	}
	if anyNull == len(alts) {
		return
	}
	for i := range vs {
		for j := i + 1; j < len(vs); j++ {
			for _, a := range vs[i].shapes {
				for _, b := range vs[j].shapes {
					if apart(a, b) {
						continue
					}
					at := u.Site
					if at.N == nil || !Own(&resolve.Node{Decl: at}) {
						at = f.Node.Decl
					}
					f.set.errorf(at, "untagged", "%s can't tell %s from %s: give each a different Literal in the same position or key, or tag the union", name, textOf(vs[i].t), textOf(vs[j].t))
					return
				}
			}
		}
	}
}

func textOf(t Type) string {
	if t.Text != "" {
		return t.Text
	}
	return t.Name
}

// CDDL writes the format as CDDL, its rules in order.
func (f *Format) CDDL() string {
	var b strings.Builder
	fmt.Fprintf(&b, "; Generated by heron from %s. Do not edit.\n", f.Name)
	for _, r := range f.Rules {
		fmt.Fprintf(&b, "%s = %s\n", r.Name, r.Body)
	}
	return b.String()
}

// statements reports an encoding's statement that stands where nothing
// is written in its encoding: outside a binding or format, or in one
// written in another encoding.
func (s *FormatSet) statements(t *resolve.Tree, c *types.Checker) {
	bindings := bind.All(t, c)
	project.Own(t, func(n *resolve.Node) bool {
		var encs []string
		where := ""
		if f := s.byNode[n]; f != nil {
			encs, where = []string{f.Encoding}, n.Name+", written in "+f.codecName()
		} else if b := bindings.Of(n); b != nil {
			encs = b.EncodingPackages(c)
			where = b.Name()
			if where == "" {
				where = "the binding"
			}
			var cs []string
			for _, e := range encs {
				cs = append(cs, e+".codec")
			}
			where += ", written in " + strings.Join(cs, " and ")
		}
		for _, st := range bind.Stmts(c, n) {
			pkg := bind.EncodingPackage(c, st)
			if pkg == nil {
				continue
			}
			call := pkg.Name + "." + st.Kind
			switch {
			case encs == nil:
				s.errorf(st.Site(), "encoding", "%s(…) is a statement of a binding or format, which says what it writes in %s.codec", call, pkg.Name)
			case !contains(encs, pkg.Name):
				s.errorf(st.Site(), "encoding", "%s(…) shapes %s.codec, and %s", call, pkg.Name, where)
			}
		}
		return true
	})
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// encodingHints name the statement that does, for a contract type, what
// an encoding annotation does for a type a format owns.
var encodingHints = map[string]string{
	"cbor.array": "write cbor.as_array(%s) in the format or binding",
	"cbor.key":   "only a type a format declares carries it; declare %s in the format's body, or leave the key to cbor.keys(…)",
	"cbor.tag":   "only a type a format declares carries it; declare %s in the format's body",
}

// annotations reports an encoding's annotation on a type no format owns,
// or on one a format of another encoding owns.
func (s *FormatSet) annotations(t *resolve.Tree, c *types.Checker) {
	project.Own(t, func(n *resolve.Node) bool {
		owner := n
		if project.KindPath(c, n) == "types.member" || n.Shape == resolve.ShapeDeclared && n.Parent != nil && c.IsType(n.Parent) && !c.IsType(n) {
			owner = n.Parent
		}
		for _, site := range append(append([]resolve.Site(nil), n.Annotations...), n.GroupAnnotations...) {
			if site.N == nil {
				continue
			}
			a := ast.Annotation{N: site.N}
			d := c.Refs[a.Path().N]
			if d == nil || d.Parent == nil || bind.Codec(c, d.Parent) == nil {
				continue
			}
			name := d.Parent.Name + "." + d.Name
			at := resolve.Site{File: site.File, N: a.Path().N, Scope: site.Scope}
			f := s.owner[owner]
			switch {
			case f == nil:
				hint := encodingHints[name]
				if hint == "" {
					hint = "declare %s in a format's body"
				}
				s.errorf(at, "encoding-annotation", "@%s stands on %s, a contract type: %s", name, owner.Name, fmt.Sprintf(hint, owner.Name))
			case f.Encoding != "" && f.Encoding != d.Parent.Name:
				s.errorf(at, "encoding-annotation", "@%s shapes %s.codec, and %s, which declares %s, is written in %s", name, d.Parent.Name, f.Name, owner.Name, f.codecName())
			}
		}
		return true
	})
}

// FormatNames lists formats' names, sorted.
func FormatNames(fs []*Format) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Name)
	}
	sort.Strings(out)
	return out
}
