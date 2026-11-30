package lint

import (
	"fmt"
	"sort"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
	"github.com/aiviarium/heron/internal/core/types"
)

// The contract migration: std/types@1's api and op, and the annotations
// that bound them to transports, become std/types@2's service, call and
// notification and the binding kinds of std/http@2, std/proto@2,
// std/jsonrpc@2, std/ws@2 and std/sparrow@2. Every finding carries one fix
// for the whole tree, so `heron fix` moves it across in one go:
//
//   - the imports of std/types, std/apis and the transport packages move to
//     their 2.0;
//   - api becomes service, op(T) call(T), op(Null) call;
//   - op() becomes a notification where it is one today, bound over
//     JSON-RPC or Sparrow and not gRPC, and a call answered with nothing
//     otherwise, since gRPC and HTTP answer it;
//   - the transport annotations go, and each api gets a binding per
//     transport it was bound to, written after it: <api>_http,
//     <api>_grpc, <api>_rpc, <api>_ws, and a facet per Sparrow facet,
//     <api>_sparrow. Annotations on types, members and errors, such as
//     @field(1) or @proto.status(NOT_FOUND), become statements of the first
//     binding of their transport, as field(Parcel.id, 1).
//
// An annotation the fix can't move, such as one whose transport has no
// binding in the tree, stays, and the checker names the binding kind that
// writes it now.

// migrated are the std packages whose 1.x the migration leaves.
var migrated = map[string]bool{"types": true, "apis": true, "http": true, "proto": true, "jsonrpc": true, "sparrow": true, "ws": true}

// annPackage guesses the package of an annotation written unqualified that
// doesn't resolve.
var annPackage = map[string]string{
	"http": "http", "path": "http", "query": "http", "header": "http", "body": "http",
	"proto": "proto", "field": "proto", "metadata": "proto",
	"jsonrpc": "jsonrpc", "params": "jsonrpc",
	"sparrow": "sparrow", "tag": "sparrow", "id": "sparrow", "sigil": "sparrow", "sparse": "sparrow", "retired": "sparrow",
	"ws": "ws", "server": "apis",
}

// mAnn is an annotation read for the migration.
type mAnn struct {
	pkg, name string
	pos       []string
	named     map[string]string
	flags     []string
	site      resolve.Site
}

func (a *mAnn) arg(i int, name string) string {
	if v, ok := a.named[name]; ok {
		return v
	}
	if i >= 0 && i < len(a.pos) {
		return a.pos[i]
	}
	return ""
}

func (a *mAnn) has(f string) bool {
	for _, x := range a.flags {
		if x == f {
			return true
		}
	}
	return false
}

type migration struct {
	c     *types.Checker
	edits map[string][]diag.Edit
	// appended holds the bindings written after each api, in order.
	appended map[*resolve.Node][]string
	anchors  []*resolve.Node
	// stmts are the statements of types, members and errors, by
	// transport, which the first binding of the transport takes.
	stmts map[string][]string
	// first is the index into appended[api] of the first binding of each
	// transport, to put the statements in.
	first   map[string]firstAt
	removed map[*syntax.Node]bool
	// left are annotations the fix can't move.
	left  []*mAnn
	finds []finding
}

type firstAt struct {
	api *resolve.Node
	i   int
}

type finding struct {
	n   *resolve.Node
	at  resolve.Site
	msg string
}

func (mg *migration) read(a ast.Annotation, site resolve.Site) *mAnn {
	segs := resolve.PathSegs(a.Path().N)
	if len(segs) == 0 {
		return nil
	}
	x := &mAnn{name: segs[len(segs)-1], named: map[string]string{}, site: resolve.Site{File: site.File, N: a.N, Scope: site.Scope}}
	if d := mg.c.Refs[a.Path().N]; d != nil && d.Parent != nil {
		x.pkg = d.Parent.Name
	} else if len(segs) > 1 {
		x.pkg = segs[0]
	} else {
		x.pkg = annPackage[x.name]
	}
	src := site.File.Src
	if a.Args().N != nil {
		for _, arg := range a.Args().Args() {
			switch arg := arg.(type) {
			case ast.PositionalArg:
				x.pos = append(x.pos, text(src, arg.Expr().Syntax()))
			case ast.NamedArg:
				if arg.Ident() != nil {
					x.named[arg.Ident().Text] = text(src, arg.Expr().Syntax())
				}
			}
		}
	}
	if a.Flags().N != nil {
		for _, t := range a.Flags().Idents() {
			x.flags = append(x.flags, t.Text)
		}
	}
	return x
}

func text(src string, n *syntax.Node) string {
	s, e := n.Span()
	return strings.TrimSpace(src[s:e])
}

func isTransport(a *mAnn) bool {
	switch a.pkg {
	case "http", "proto", "jsonrpc", "sparrow", "ws":
		return true
	case "apis":
		return a.name == "server"
	}
	return false
}

func (mg *migration) edit(f *resolve.File, start, end int, s string) {
	mg.edits[string(f.ID)] = append(mg.edits[string(f.ID)], diag.Edit{File: string(f.ID), Start: start, End: end, New: s})
}

// remove takes an annotation out, with its line when it stands alone on
// one.
func (mg *migration) remove(a *mAnn) {
	if mg.removed[a.site.N] {
		return
	}
	mg.removed[a.site.N] = true
	src := a.site.File.Src
	s, e := a.site.N.Span()
	ls := s
	for ls > 0 && (src[ls-1] == ' ' || src[ls-1] == '\t') {
		ls--
	}
	end := e
	for end < len(src) && (src[end] == ' ' || src[end] == '\t') {
		end++
	}
	if (ls == 0 || src[ls-1] == '\n') && (end == len(src) || src[end] == '\n') {
		if end < len(src) {
			end++
		}
		mg.edit(a.site.File, ls, end, "")
		return
	}
	mg.edit(a.site.File, s, end, "")
}

func annsOf(mg *migration, n *resolve.Node) []*mAnn {
	var out []*mAnn
	for _, s := range n.Annotations {
		if s.N == nil || s.N.Kind != syntax.Annotation {
			continue
		}
		if a := mg.read(ast.Annotation{N: s.N}, s); a != nil {
			out = append(out, a)
		}
	}
	return out
}

func findAnn(as []*mAnn, pkg, name string) *mAnn {
	for _, a := range as {
		if a.pkg == pkg && a.name == name {
			return a
		}
	}
	return nil
}

type mParam struct {
	name string
	anns []*mAnn
}

func paramsOf(mg *migration, op *resolve.Node) []mParam {
	if op.Decl.N == nil || op.Decl.N.Kind != syntax.Declare {
		return nil
	}
	var out []mParam
	for _, p := range (ast.Declare{N: op.Decl.N}).Params().Params() {
		if p.Ident() == nil {
			continue
		}
		mp := mParam{name: p.Ident().Text}
		for _, a := range p.Annotations() {
			if x := mg.read(a, op.Decl); x != nil {
				mp.anns = append(mp.anns, x)
			}
		}
		out = append(out, mp)
	}
	return out
}

func joinArgs(args []string) string { return strings.Join(args, ", ") }

func call(kind string, args []string) string { return kind + "(" + joinArgs(args) + ")" }

// contractMigration reports std/types@1's api and op, with the fix that
// moves the tree to std/types@2 and binding kinds.
func contractMigration(in *Input) {
	c := in.Checker
	mg := &migration{c: c, edits: map[string][]diag.Edit{}, appended: map[*resolve.Node][]string{}, stmts: map[string][]string{}, first: map[string]firstAt{}, removed: map[*syntax.Node]bool{}}
	var apis, ops []*resolve.Node
	var all []*resolve.Node
	project.Own(in.Tree, func(n *resolve.Node) bool {
		if n.Decl.File == nil || n.Decl.File.Expansion != nil {
			return true
		}
		all = append(all, n)
		switch project.KindPath(c, n) {
		case "types.api":
			apis = append(apis, n)
		case "types.op":
			ops = append(ops, n)
		}
		return true
	})
	if len(apis) == 0 && len(ops) == 0 {
		return
	}
	mg.imports(in.Tree)
	facets := map[string]*facetMig{}
	var facetOrder []string
	for _, api := range apis {
		mg.api(api, facets, &facetOrder)
	}
	for _, op := range ops {
		if op.Parent == nil || project.KindPath(c, op.Parent) != "types.api" {
			mg.finds = append(mg.finds, finding{op, op.Decl, fmt.Sprintf("op %s is std/types@1's, and stands outside an api: put it in a service as a call", op.Name)})
		}
	}
	for _, name := range facetOrder {
		f := facets[name]
		mg.addBinding("sparrow", f.api, f.text())
	}
	// Annotations on types, members, enum values and errors.
	for _, n := range all {
		k := project.KindPath(c, n)
		if k == "types.api" || k == "types.op" {
			continue
		}
		for _, a := range annsOf(mg, n) {
			if !isTransport(a) {
				continue
			}
			mg.typeAnn(n, a)
		}
	}
	for transport, ss := range mg.stmts {
		at, ok := mg.first[transport]
		if !ok {
			continue
		}
		b := mg.appended[at.api][at.i]
		i := strings.LastIndex(b, "}")
		var body strings.Builder
		if !strings.HasSuffix(strings.TrimRight(b[:i], " \n"), "{") {
			body.WriteString("\n")
		}
		for _, s := range ss {
			body.WriteString("  " + s + "\n")
		}
		mg.appended[at.api][at.i] = strings.TrimRight(b[:i], " ") + body.String() + b[i:]
	}
	for _, api := range mg.anchors {
		f := api.Decl.File
		src := f.Src
		start, end := api.Decl.N.Span()
		ls := start
		for ls > 0 && src[ls-1] != '\n' {
			ls--
		}
		indent := ""
		for i := ls; i < start && (src[i] == ' ' || src[i] == '\t'); i++ {
			indent += string(src[i])
		}
		var b strings.Builder
		for _, x := range mg.appended[api] {
			b.WriteString("\n")
			for _, line := range strings.Split(strings.TrimRight(x, "\n"), "\n") {
				if line == "" {
					b.WriteString("\n")
				} else {
					b.WriteString("\n" + indent + line)
				}
			}
		}
		mg.edit(f, end, end, b.String())
	}
	var edits []diag.Edit
	var files []string
	for f := range mg.edits {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		es := mg.edits[f]
		sort.SliceStable(es, func(i, j int) bool { return es[i].Start < es[j].Start })
		edits = append(edits, es...)
	}
	fix := []diag.Fix{{Title: "Move the tree to service, call and binding kinds", Edits: edits}}
	for _, api := range apis {
		at := api.Decl
		if t, ok := (ast.Declare{N: api.Decl.N}).Type().(ast.NamedType); ok && api.Decl.N.Kind == syntax.Declare {
			at = resolve.Site{File: api.Decl.File, N: t.Path().N}
		}
		s, e := at.Span()
		in.ReportFix(api, api.Decl.File, s, e, diag.Warning, fmt.Sprintf("api %s is std/types@1's: it's a service now, bound to its transports by binding kinds", api.Name), fix)
	}
	for _, op := range ops {
		at := op.Decl
		if t, ok := (ast.Declare{N: op.Decl.N}).Type().(ast.NamedType); ok && op.Decl.N.Kind == syntax.Declare {
			at = resolve.Site{File: op.Decl.File, N: t.Path().N}
		}
		s, e := at.Span()
		in.ReportFix(op, op.Decl.File, s, e, diag.Warning, fmt.Sprintf("op %s is std/types@1's: it's a %s now", op.Name, mg.opKind(op)), fix)
	}
	for _, f := range mg.finds {
		in.Report(f.n, f.at, diag.Warning, f.msg)
	}
	for _, a := range mg.left {
		s, e := a.site.Span()
		in.ReportAt(in.Tree.Root, a.site.File, s, e, diag.Warning, fmt.Sprintf("@%s.%s can't be moved: %s", a.pkg, a.name, types.TransportAnnotation([]string{a.pkg, a.name})))
	}
}

// imports moves the imports of the migrated packages to their 2.0.
func (mg *migration) imports(t *resolve.Tree) {
	for _, f := range t.Files {
		if f.ID.IsStd() || f.Expansion != nil || f.Tree == nil {
			continue
		}
		f.Tree.Root.Walk(func(n *syntax.Node) bool {
			if n.Kind != syntax.StringLit {
				return true
			}
			v, _ := resolve.StringValue(n)
			name, ver, ok := strings.Cut(v, "@")
			if !ok || ver != "1" || !strings.HasPrefix(name, "std/") || !migrated[strings.TrimPrefix(name, "std/")] {
				return false
			}
			start, end := n.Span()
			mg.edit(f, start, end, `"`+name+`@2"`)
			return false
		})
	}
}

// opKind is what an op becomes: call, or notification where it's one
// today.
func (mg *migration) opKind(op *resolve.Node) string {
	if returnsOf(op) != "" {
		return "call"
	}
	api := op.Parent
	if api == nil {
		return "call"
	}
	aas, oas := annsOf(mg, api), annsOf(mg, op)
	jsonrpc := findAnn(aas, "jsonrpc", "jsonrpc") != nil || findAnn(oas, "jsonrpc", "jsonrpc") != nil
	sparrow := findAnn(aas, "sparrow", "sparrow") != nil
	proto := findAnn(aas, "proto", "proto") != nil
	if (jsonrpc || sparrow) && !proto {
		return "notification"
	}
	return "call"
}

// returnsOf is an op's result as written, "" for none; Null is a call
// with no result, which stays "Null".
func returnsOf(op *resolve.Node) string {
	if op.Decl.N == nil || op.Decl.N.Kind != syntax.Declare {
		return ""
	}
	t, ok := (ast.Declare{N: op.Decl.N}).Type().(ast.NamedType)
	if !ok || t.Args().N == nil {
		return ""
	}
	for _, a := range t.Args().Args() {
		switch a := a.(type) {
		case ast.PositionalArg:
			return text(op.Decl.File.Src, a.Expr().Syntax())
		case ast.NamedArg:
			if a.Ident() != nil && a.Ident().Text == "returns" {
				return text(op.Decl.File.Src, a.Expr().Syntax())
			}
		}
	}
	return ""
}

// kindSlot rewrites a node's kind slot.
func (mg *migration) kindSlot(n *resolve.Node, kind string, dropResult bool) {
	if n.Decl.N == nil || n.Decl.N.Kind != syntax.Declare {
		return
	}
	t, ok := (ast.Declare{N: n.Decl.N}).Type().(ast.NamedType)
	if !ok {
		return
	}
	f := n.Decl.File
	if !dropResult {
		s, e := t.Path().N.Span()
		mg.edit(f, s, e, kind)
		return
	}
	var args []string
	first := true
	if t.Args().N != nil {
		for _, a := range t.Args().Args() {
			switch a := a.(type) {
			case ast.PositionalArg:
				if first {
					first = false
					continue
				}
				args = append(args, text(f.Src, a.Expr().Syntax()))
			case ast.NamedArg:
				if a.Ident() != nil && a.Ident().Text == "returns" {
					continue
				}
				args = append(args, text(f.Src, a.Syntax()))
			}
		}
	}
	out := kind
	if t.Flags().N != nil {
		out += text(f.Src, t.Flags().N)
	}
	if len(args) > 0 {
		out = call(out, args)
	}
	s, e := t.Syntax().Span()
	mg.edit(f, s, e, out)
}

func (mg *migration) addBinding(transport string, api *resolve.Node, text string) {
	if _, ok := mg.appended[api]; !ok {
		mg.anchors = append(mg.anchors, api)
	}
	if _, ok := mg.first[transport]; !ok {
		mg.first[transport] = firstAt{api, len(mg.appended[api])}
	}
	mg.appended[api] = append(mg.appended[api], text)
}

type facetMig struct {
	name, version, id string
	api               *resolve.Node
	node              string
	services          []string
	retired           []string
	servers           []string
}

func (f *facetMig) text() string {
	args := []string{f.name}
	if f.version != "" {
		args = append(args, "version = "+f.version)
	}
	if f.id != "" {
		args = append(args, "id = "+f.id)
	}
	var b strings.Builder
	b.WriteString(f.node + ": sparrow.facet(" + joinArgs(args) + ") {\n")
	for _, s := range f.servers {
		b.WriteString("  server(" + s + ")\n")
	}
	if len(f.servers) > 0 {
		b.WriteString("\n")
	}
	for i, s := range f.services {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(s)
	}
	for _, r := range f.retired {
		b.WriteString("  retired(" + r + ")\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func block(head string, servers []string, entries []string) string {
	var b strings.Builder
	b.WriteString(head + " {\n")
	for _, s := range servers {
		b.WriteString("  server(" + s + ")\n")
	}
	if len(servers) > 0 && len(entries) > 0 {
		b.WriteString("\n")
	}
	for _, e := range entries {
		b.WriteString("  " + e + "\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// api moves one api: its kind, its ops' kinds, and its transport
// annotations into bindings.
func (mg *migration) api(api *resolve.Node, facets map[string]*facetMig, order *[]string) {
	c := mg.c
	mg.kindSlot(api, "service", false)
	aas := annsOf(mg, api)
	var servers []string
	for _, a := range aas {
		if a.pkg == "apis" && a.name == "server" {
			servers = append(servers, a.arg(0, "url"))
			mg.remove(a)
		}
	}
	var ops []*resolve.Node
	for _, ch := range api.Children {
		if project.KindPath(c, ch) == "types.op" {
			ops = append(ops, ch)
		}
	}
	type opInfo struct {
		op     *resolve.Node
		anns   []*mAnn
		params []mParam
		kind   string
	}
	var infos []opInfo
	for _, op := range ops {
		kind := mg.opKind(op)
		ret := returnsOf(op)
		mg.kindSlot(op, kind, ret == "" || ret == "Null")
		infos = append(infos, opInfo{op, annsOf(mg, op), paramsOf(mg, op), kind})
	}

	// HTTP.
	httpAPI := findAnn(aas, "http", "http")
	var httpEntries []string
	for _, oi := range infos {
		a := findAnn(oi.anns, "http", "http")
		if a == nil || a.arg(0, "path") == "" {
			continue
		}
		method := "get"
		for _, m := range []string{"get", "post", "put", "patch", "delete"} {
			if a.has(m) {
				method = m
			}
		}
		args := []string{a.arg(0, "path")}
		for _, p := range oi.params {
			for _, pa := range p.anns {
				if pa.pkg != "http" {
					continue
				}
				switch pa.name {
				case "path", "query", "body":
					args = append(args, p.name+" = "+pa.name+"()")
				case "header":
					args = append(args, p.name+" = "+call("header", pa.pos))
				}
			}
		}
		httpEntries = append(httpEntries, oi.op.Name+" = "+call(method, args))
	}
	if httpAPI != nil || len(httpEntries) > 0 {
		args := []string{api.Name}
		if httpAPI != nil {
			if bp := httpAPI.arg(-1, "base_path"); bp != "" {
				args = append(args, "base_path = "+bp)
			}
		}
		mg.addBinding("http", api, block(api.Name+"_http: "+call("http.binding", args), servers, httpEntries))
	}

	// WebSocket.
	wsAPI := findAnn(aas, "ws", "ws")
	var wsEntries []string
	for _, oi := range infos {
		a := findAnn(oi.anns, "ws", "ws")
		switch {
		case a != nil:
			wsEntries = append(wsEntries, oi.op.Name+" = "+call("message", []string{"path = " + a.arg(0, "path")}))
		case wsAPI != nil:
			wsEntries = append(wsEntries, oi.op.Name+" = message()")
		}
	}
	if wsAPI != nil || len(wsEntries) > 0 {
		args := []string{api.Name}
		if wsAPI != nil {
			args = append(args, "path = "+wsAPI.arg(0, "path"))
		}
		mg.addBinding("ws", api, block(api.Name+"_ws: "+call("ws.socket", args), servers, wsEntries))
	}

	// gRPC.
	if pa := findAnn(aas, "proto", "proto"); pa != nil && pa.arg(0, "package") != "" {
		args := []string{api.Name, pa.arg(0, "package")}
		if v := pa.arg(-1, "protocols"); v != "" {
			args = append(args, "protocols = "+v)
		}
		if v := pa.arg(-1, "service"); v != "" {
			args = append(args, "name = "+v)
		}
		var entries []string
		for _, oi := range infos {
			if oi.kind == "notification" {
				continue
			}
			var eargs []string
			if a := findAnn(oi.anns, "proto", "proto"); a != nil {
				if v := a.arg(-1, "method"); v != "" {
					eargs = append(eargs, v)
				}
				for _, k := range []string{"idempotency", "timeout"} {
					if v := a.arg(-1, k); v != "" {
						eargs = append(eargs, k+" = "+v)
					}
				}
			}
			for _, p := range oi.params {
				for _, x := range p.anns {
					switch {
					case x.pkg == "proto" && x.name == "metadata":
						eargs = append(eargs, p.name+" = "+call("metadata", x.pos))
					case x.pkg == "proto" && x.name == "field":
						fl := ""
						if len(x.flags) > 0 {
							fl = "<" + strings.Join(x.flags, ", ") + ">"
						}
						eargs = append(eargs, p.name+" = "+call("field"+fl, x.pos))
					}
				}
			}
			if len(eargs) > 0 {
				entries = append(entries, oi.op.Name+" = "+call("method", eargs))
			}
		}
		mg.addBinding("proto", api, block(api.Name+"_grpc: "+call("proto.service<all_calls>", args), servers, entries))
	}

	// JSON-RPC.
	ja := findAnn(aas, "jsonrpc", "jsonrpc")
	var rpcEntries []string
	for _, oi := range infos {
		a := findAnn(oi.anns, "jsonrpc", "jsonrpc")
		var eargs []string
		if a != nil {
			if v := a.arg(0, "method"); v != "" {
				eargs = append(eargs, v)
			}
			if v := a.arg(-1, "params"); v != "" {
				eargs = append(eargs, "params = "+v)
			}
		}
		for _, p := range oi.params {
			for _, x := range p.anns {
				if x.pkg == "jsonrpc" && x.name == "params" {
					eargs = append(eargs, p.name+" = params()")
				}
			}
		}
		if a == nil && len(eargs) == 0 {
			continue
		}
		kind := "method"
		if oi.kind == "notification" {
			kind = "notification"
		}
		rpcEntries = append(rpcEntries, oi.op.Name+" = "+call(kind, eargs))
	}
	if ja != nil || len(rpcEntries) > 0 {
		head := "jsonrpc.binding"
		args := []string{api.Name}
		if ja != nil {
			head += "<all_calls>"
			for _, k := range []string{"framing", "params", "batch"} {
				if v := ja.arg(-1, k); v != "" {
					args = append(args, k+" = "+v)
				}
			}
			if v := ja.arg(-1, "encoding"); v != "" && !strings.HasSuffix(v, "json") {
				mg.left = append(mg.left, ja)
			}
		}
		mg.addBinding("jsonrpc", api, block(api.Name+"_rpc: "+call(head, args), servers, rpcEntries))
	}

	// Sparrow.
	if sa := findAnn(aas, "sparrow", "sparrow"); sa != nil {
		name := sa.arg(0, "facet")
		if name == "" {
			name = `"` + strings.ToLower(strings.ReplaceAll(api.Name, "_", "-")) + `"`
		}
		fm := facets[name]
		if fm == nil {
			fm = &facetMig{name: name, api: api, node: api.Name + "_sparrow", servers: servers}
			facets[name] = fm
			*order = append(*order, name)
		}
		if v := sa.arg(-1, "version"); v != "" {
			fm.version = v
		}
		if v := sa.arg(-1, "facet_id"); v != "" {
			fm.id = v
		}
		if r := findAnn(aas, "sparrow", "retired"); r != nil {
			var rargs []string
			for _, k := range []string{"types", "services", "methods", "sigils"} {
				if v := r.arg(-1, k); v != "" {
					rargs = append(rargs, k+" = "+v)
				}
			}
			fm.retired = append(fm.retired, joinArgs(rargs))
		}
		sargs := []string{api.Name}
		if v := sa.arg(-1, "service"); v != "" {
			sargs = append(sargs, "name = "+v)
		}
		if v := sa.arg(-1, "id"); v != "" {
			sargs = append(sargs, "id = "+v)
		}
		var b strings.Builder
		b.WriteString("  " + call("service", sargs) + " {\n")
		for _, oi := range infos {
			kind := "method"
			if oi.kind == "notification" {
				kind = "notification"
			}
			var eargs, flags []string
			if a := findAnn(oi.anns, "sparrow", "sparrow"); a != nil {
				if v := a.arg(-1, "id"); v != "" {
					eargs = append(eargs, v)
				}
				if v := a.arg(-1, "method"); v != "" {
					eargs = append(eargs, "name = "+v)
				}
				for _, fl := range []string{"idempotent", "shared"} {
					if a.arg(-1, fl) == "true" && kind == "method" {
						flags = append(flags, fl)
					}
				}
			}
			for _, p := range oi.params {
				for _, x := range p.anns {
					if x.pkg == "sparrow" && x.name == "tag" {
						eargs = append(eargs, p.name+" = "+call("tag", x.pos))
					}
				}
			}
			k := kind
			if len(flags) > 0 {
				k += "<" + strings.Join(flags, ", ") + ">"
			}
			b.WriteString("    " + oi.op.Name + " = " + call(k, eargs) + "\n")
		}
		b.WriteString("  }\n")
		fm.services = append(fm.services, b.String())
	}

	// The annotations the bindings now hold.
	for _, a := range aas {
		if isTransport(a) {
			mg.remove(a)
		}
	}
	for _, oi := range infos {
		for _, a := range oi.anns {
			if isTransport(a) {
				mg.remove(a)
			}
		}
		for _, p := range oi.params {
			for _, a := range p.anns {
				if isTransport(a) {
					mg.remove(a)
				}
			}
		}
	}
}

// typeAnn moves an annotation of a type, member, enum value or error into
// a statement of the first binding of its transport.
func (mg *migration) typeAnn(n *resolve.Node, a *mAnn) {
	path := n.Name
	for p := n.Parent; p != nil && p.Name != "" && p.Shape != resolve.ShapeMounted && !mg.c.IsPackage(p); p = p.Parent {
		if p.Parent == nil {
			break
		}
		path = p.Name + "." + path
	}
	var stmt, transport string
	switch {
	case a.pkg == "proto" && a.name == "field":
		fl := ""
		if len(a.flags) > 0 {
			fl = "<" + strings.Join(a.flags, ", ") + ">"
		}
		stmt, transport = call("field"+fl, append([]string{path}, a.pos...)), "proto"
	case a.pkg == "proto" && a.name == "reserved":
		stmt, transport = call("reserved", append([]string{path}, a.pos...)), "proto"
	case a.pkg == "proto" && a.name == "status":
		stmt, transport = call("code", []string{path, a.arg(0, "code")}), "proto"
	case a.pkg == "jsonrpc" && a.name == "code":
		stmt, transport = call("code", []string{path, a.arg(0, "code")}), "jsonrpc"
	case a.pkg == "sparrow" && a.name == "tag":
		stmt, transport = call("tag", []string{path, a.arg(0, "n")}), "sparrow"
	case a.pkg == "sparrow" && a.name == "id":
		stmt, transport = call("type_id", []string{path, a.arg(0, "n")}), "sparrow"
	case a.pkg == "sparrow" && a.name == "sigil":
		stmt, transport = call("sigil", []string{path, a.arg(0, "n")}), "sparrow"
	case a.pkg == "sparrow" && a.name == "sparse":
		stmt, transport = call("sparse", []string{path}), "sparrow"
	case a.pkg == "sparrow" && a.name == "reserved":
		stmt, transport = call("reserved", append([]string{path}, a.pos...)), "sparrow"
	case a.pkg == "sparrow" && a.name == "status":
		stmt, transport = call("code", []string{path, a.arg(0, "code")}), "sparrow"
	default:
		mg.left = append(mg.left, a)
		return
	}
	if _, ok := mg.first[transport]; !ok {
		mg.left = append(mg.left, a)
		return
	}
	mg.stmts[transport] = append(mg.stmts[transport], stmt)
	mg.remove(a)
}
