// Command sparrow-import writes Heron source for Sparrow interface
// documents, so that an interface built some other way is written in
// Heron once and `heron generate sparrow` gives back the same bytes:
//
//	go run ./scripts/sparrow-import -out DIR [-lib 64-127,512-] FILE.sparrow...
//
// Each FILE is one interface document in canonical CBOR. Each interface
// becomes DIR/<name>/index.heron, a tree of its own; the types whose ids
// fall in -lib, the libraries several interfaces share, are written once,
// to DIR/lib.heron, which every tree includes, and must be the same in
// every document. Docs come back through doc_key = "doc"; any other
// annotation is written where Heron can write one, and an interface that
// needs what Heron can't write is refused, saying what.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"

	schema "github.com/aiviarium/heron/internal/core/rpc/sparrowschema"
)

const docKey = "doc"

// reserved are the words a call can't be named by.
var reserved = map[string]bool{"import": true, "include": true, "let": true, "do": true, "fn": true, "if": true, "else": true, "for": true, "match": true, "return": true, "true": true, "false": true, "null": true}

func main() {
	out := flag.String("out", "", "the folder to write the trees into")
	lib := flag.String("lib", "64-127,512-", "the type ids of the shared libraries, as ranges")
	flag.Parse()
	if *out == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: sparrow-import -out DIR [-lib RANGES] FILE.sparrow...")
		os.Exit(2)
	}
	if err := run(*out, *lib, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "sparrow-import:", err)
		os.Exit(1)
	}
}

type idRange struct{ lo, hi uint64 }

func parseRanges(s string) ([]idRange, error) {
	var rs []idRange
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		lo, hi, _ := strings.Cut(p, "-")
		a, err := strconv.ParseUint(lo, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("-lib %q: %v", s, err)
		}
		b := ^uint64(0)
		if hi != "" {
			if b, err = strconv.ParseUint(hi, 10, 64); err != nil {
				return nil, fmt.Errorf("-lib %q: %v", s, err)
			}
		}
		rs = append(rs, idRange{a, b})
	}
	return rs, nil
}

func inLib(rs []idRange, id uint64) bool {
	for _, r := range rs {
		if id >= r.lo && id <= r.hi {
			return true
		}
	}
	return false
}

func run(out, libSpec string, files []string) error {
	ranges, err := parseRanges(libSpec)
	if err != nil {
		return err
	}
	var ifaces []*schema.Interface
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		i, err := schema.DecodeInterface(b)
		if err != nil {
			return fmt.Errorf("%s: %v", f, err)
		}
		ifaces = append(ifaces, i)
	}
	// The shared library: every type in its ranges, the same wherever it
	// appears, with the enum values' sigils it brings.
	lib := map[uint64]*schema.TypeDef{}
	libSigils := map[uint64]*schema.Sigil{}
	from := map[uint64]string{}
	for _, i := range ifaces {
		for k := range i.Types {
			t := &i.Types[k]
			if !inLib(ranges, t.ID) {
				continue
			}
			if prev, ok := lib[t.ID]; ok {
				if !reflect.DeepEqual(norm(*prev), norm(*t)) {
					return fmt.Errorf("type %d is %s in %s and %s in %s, differently: a library type is the same everywhere", t.ID, prev.Name, from[t.ID], t.Name, i.Name)
				}
				continue
			}
			lib[t.ID], from[t.ID] = t, i.Name
			for _, v := range t.Values {
				libSigils[v] = i.Sigil(v)
			}
		}
	}
	// Library types go in lib.heron, which every tree includes, except
	// one with the name of some interface's own type, and those that reach
	// it: they go in files by the interfaces that hold them, which only
	// those include.
	own := map[string]bool{}
	for _, i := range ifaces {
		for _, t := range i.Types {
			if lib[t.ID] == nil {
				own[t.Name] = true
			}
		}
	}
	apart := map[uint64]bool{}
	for id, t := range lib {
		apart[id] = own[t.Name]
	}
	for changed := true; changed; {
		changed = false
		for id, t := range lib {
			if !apart[id] && reaches(t, apart) {
				apart[id], changed = true, true
			}
		}
	}
	users := map[uint64][]string{}
	for _, i := range ifaces {
		for _, t := range i.Types {
			if lib[t.ID] != nil {
				users[t.ID] = append(users[t.ID], i.Name)
			}
		}
	}
	var all []*schema.TypeDef
	for _, t := range lib {
		all = append(all, t)
	}
	sort.Slice(all, func(a, b int) bool { return all[a].ID < all[b].ID })
	groups := map[string][]*schema.TypeDef{}
	var keys []string
	for _, t := range all {
		k := ""
		if apart[t.ID] {
			k = strings.Join(users[t.ID], " ")
		}
		if groups[k] == nil {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], t)
	}
	w := &writer{}
	includes := map[string][]string{}
	for _, k := range keys {
		ts := groups[k]
		file, of := "lib.heron", "the interfaces beside it"
		if k != "" {
			file, of = "lib/"+strings.ToLower(ts[0].Name)+".heron", strings.Join(users[ts[0].ID], ", ")
		}
		var buf bytes.Buffer
		fmt.Fprintf(&buf, "// Library types of %s, written once. Generated from\n// their documents by heron's scripts/sparrow-import; edit it as source.\n", of)
		for _, t := range ts {
			if err := w.typeDecl(&buf, t, func(id uint64) *schema.Sigil { return libSigils[id] }, lookupIn(all)); err != nil {
				return err
			}
		}
		if err := writeFile(filepath.Join(out, file), buf.Bytes()); err != nil {
			return err
		}
		in := users[ts[0].ID]
		if k == "" {
			in = nil
			for _, i := range ifaces {
				in = append(in, i.Name)
			}
		}
		for _, n := range in {
			includes[n] = append(includes[n], file)
		}
	}
	for _, i := range ifaces {
		src, err := w.iface(i, ranges, includes[i.Name])
		if err != nil {
			return fmt.Errorf("%s: %v", i.Name, err)
		}
		if err := writeFile(filepath.Join(out, i.Name, "index.heron"), src); err != nil {
			return err
		}
	}
	return nil
}

// reaches reports whether a type refers to one of the ids.
func reaches(t *schema.TypeDef, ids map[uint64]bool) bool {
	var in func(r schema.TypeRef) bool
	in = func(r schema.TypeRef) bool {
		switch {
		case r.Kind == schema.RefNamed:
			return ids[r.ID]
		case r.Key != nil && in(*r.Key):
			return true
		}
		return r.Elem != nil && in(*r.Elem)
	}
	if t.Kind == schema.KindAlias {
		return in(t.Target)
	}
	for _, f := range t.Fields {
		if in(f.Type) {
			return true
		}
	}
	return false
}

func lookupIn(ts []*schema.TypeDef) func(uint64) *schema.TypeDef {
	return func(id uint64) *schema.TypeDef {
		for _, t := range ts {
			if t.ID == id {
				return t
			}
		}
		return nil
	}
}

// norm drops nil-versus-empty differences before two definitions are
// compared.
func norm(t schema.TypeDef) schema.TypeDef {
	if len(t.Annotations) == 0 {
		t.Annotations = nil
	}
	fs := make([]schema.Field, len(t.Fields))
	for i, f := range t.Fields {
		if len(f.Annotations) == 0 {
			f.Annotations = nil
		}
		fs[i] = f
	}
	t.Fields = fs
	if len(t.Values) == 0 {
		t.Values = nil
	}
	return t
}

func writeFile(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

type writer struct{}

// snake is a camel-case Sparrow name as Heron writes it with case = camel,
// refused when case = camel wouldn't give it back.
func snake(name string) (string, error) {
	var sb strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				sb.WriteByte('_')
			}
			sb.WriteRune(unicode.ToLower(r))
			continue
		}
		sb.WriteRune(r)
	}
	s := sb.String()
	if schema.Camel(s) != name {
		return "", fmt.Errorf("the name %s can't be written with case = camel", name)
	}
	return s, nil
}

func doc(buf *bytes.Buffer, indent string, a schema.Annotations) error {
	v, ok := a[docKey]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok || strings.ContainsAny(s, "\n\r") || s != strings.TrimSpace(s) || strings.Contains(s, "  ") {
		return fmt.Errorf("the doc %q isn't one line of text Heron gives back", v)
	}
	fmt.Fprintf(buf, "%s/// %s\n", indent, strings.NewReplacer(`\`, `\\`, "<", `\<`, "[", `\[`, "$", `\$`).Replace(s))
	return nil
}

// others are an element's annotations besides its doc.
func others(a schema.Annotations) []string {
	var ks []string
	for k := range a {
		if k != docKey {
			ks = append(ks, k)
		}
	}
	sort.Strings(ks)
	return ks
}

func literal(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return strconv.Quote(x), nil
	case bool:
		return strconv.FormatBool(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case uint64:
		return strconv.FormatUint(x, 10), nil
	case []any:
		var ps []string
		for _, e := range x {
			p, err := literal(e)
			if err != nil {
				return "", err
			}
			ps = append(ps, p)
		}
		return "[" + strings.Join(ps, ", ") + "]", nil
	}
	return "", fmt.Errorf("the annotation value %#v has no Heron literal here", v)
}

func (w *writer) ref(r schema.TypeRef, typ func(uint64) *schema.TypeDef) (string, error) {
	switch r.Kind {
	case schema.RefList:
		e, err := w.ref(*r.Elem, typ)
		return "List(" + e + ")", err
	case schema.RefMap:
		k, err := w.ref(*r.Key, typ)
		if err != nil {
			return "", err
		}
		v, err := w.ref(*r.Elem, typ)
		return "Map(" + k + ", " + v + ")", err
	case schema.RefOptional:
		e, err := w.ref(*r.Elem, typ)
		return e + " | Null", err
	case schema.RefByteStream:
		return "sparrow.ByteStream", nil
	case schema.RefNamed:
		switch r.ID {
		case schema.TypeUnit:
			return "Null", nil
		case schema.TypeBool:
			return "Bool", nil
		case schema.TypeInt:
			return "Int", nil
		case schema.TypeUint:
			return "u64", nil
		case schema.TypeFloat32:
			return "f32", nil
		case schema.TypeFloat64:
			return "Float", nil
		case schema.TypeString:
			return "String", nil
		case schema.TypeBytes:
			return "Bytes", nil
		case schema.TypeTimestamp:
			return "Timestamp", nil
		case schema.TypeUUID:
			return "Uuid", nil
		case schema.TypeDynamic:
			return "Any", nil
		case schema.TypeSymbol:
			return "sparrow.Symbol", nil
		}
		if t := typ(r.ID); t != nil {
			return t.Name, nil
		}
		return "", fmt.Errorf("no type %d", r.ID)
	}
	return "", fmt.Errorf("a %v reference only a method's input or output can be", r.Kind)
}

func (w *writer) typeDecl(buf *bytes.Buffer, t *schema.TypeDef, sigil func(uint64) *schema.Sigil, typ func(uint64) *schema.TypeDef) error {
	buf.WriteByte('\n')
	if err := doc(buf, "", t.Annotations); err != nil {
		return fmt.Errorf("type %s: %v", t.Name, err)
	}
	switch t.Kind {
	case schema.KindAlias:
		r, err := w.ref(t.Target, typ)
		if err != nil {
			return fmt.Errorf("type %s: %v", t.Name, err)
		}
		fmt.Fprintf(buf, "%s = %s\n", t.Name, r)
		return nil
	case schema.KindEnum:
		fmt.Fprintf(buf, "%s: enum {\n", t.Name)
		for _, id := range t.Values {
			s := sigil(id)
			if s == nil {
				return fmt.Errorf("enum %s: no sigil %d", t.Name, id)
			}
			if ks := others(s.Annotations); len(ks) > 0 {
				return fmt.Errorf("sigil %s has annotations Heron can't write: %v", s.Name, ks)
			}
			v, ok := strings.CutPrefix(s.Name, t.Name+".")
			if !ok {
				return fmt.Errorf("enum %s has the value %s", t.Name, s.Name)
			}
			n, err := snake(v)
			if err != nil {
				return err
			}
			if err := doc(buf, "  ", s.Annotations); err != nil {
				return fmt.Errorf("sigil %s: %v", s.Name, err)
			}
			fmt.Fprintf(buf, "  %s: Self\n", n)
		}
		buf.WriteString("}\n")
		return nil
	}
	kw := "type"
	if t.Kind == schema.KindUnion {
		kw = "union"
	}
	fmt.Fprintf(buf, "%s: %s {\n", t.Name, kw)
	for k, f := range t.Fields {
		if f.Tag != uint64(k) {
			return fmt.Errorf("type %s: field %s has tag %d, not %d: Heron tags fields in order", t.Name, f.Name, f.Tag, k)
		}
		if f.Removed() {
			continue
		}
		if f.Flags&^schema.FieldOptional != 0 {
			return fmt.Errorf("type %s: field %s has flags %#x", t.Name, f.Name, f.Flags)
		}
		if ks := others(f.Annotations); len(ks) > 0 {
			return fmt.Errorf("type %s: field %s has annotations Heron can't write: %v", t.Name, f.Name, ks)
		}
		n, err := snake(f.Name)
		if err != nil {
			return fmt.Errorf("type %s: %v", t.Name, err)
		}
		r, err := w.ref(f.Type, typ)
		if err != nil {
			return fmt.Errorf("type %s: field %s: %v", t.Name, f.Name, err)
		}
		if err := doc(buf, "  ", f.Annotations); err != nil {
			return fmt.Errorf("type %s: field %s: %v", t.Name, f.Name, err)
		}
		opt := ""
		if f.Optional() {
			opt = "?"
		}
		fmt.Fprintf(buf, "  %s%s: %s\n", n, opt, r)
	}
	buf.WriteString("}\n")
	return nil
}

// tombstones are a type's removed fields, as its entry's body writes
// them: each after the member before it.
func (w *writer) tombstones(t *schema.TypeDef, typ func(uint64) *schema.TypeDef) ([]string, error) {
	var out []string
	after := ""
	for _, f := range t.Fields {
		n, err := snake(f.Name)
		if err != nil {
			return nil, fmt.Errorf("type %s: %v", t.Name, err)
		}
		if !f.Removed() {
			after = n
			continue
		}
		if f.Flags&^(schema.FieldOptional|schema.FieldRemoved) != 0 {
			return nil, fmt.Errorf("type %s: field %s has flags %#x", t.Name, f.Name, f.Flags)
		}
		if ks := others(f.Annotations); len(ks) > 0 {
			return nil, fmt.Errorf("type %s: removed field %s has annotations Heron can't write: %v", t.Name, f.Name, ks)
		}
		r, err := w.ref(f.Type, typ)
		if err != nil {
			return nil, fmt.Errorf("type %s: field %s: %v", t.Name, f.Name, err)
		}
		var d bytes.Buffer
		if err := doc(&d, "    ", f.Annotations); err != nil {
			return nil, fmt.Errorf("type %s: field %s: %v", t.Name, f.Name, err)
		}
		opt := ""
		if f.Optional() {
			opt = "?"
		}
		line := fmt.Sprintf("    removed(%s%s: %s", n, opt, r)
		if after != "" {
			line += ", after = " + after
		}
		if d.Len() > 0 {
			out = append(out, strings.TrimSuffix(d.String(), "\n"))
		}
		out = append(out, line+")")
	}
	return out, nil
}

func (w *writer) iface(i *schema.Interface, ranges []idRange, includes []string) ([]byte, error) {
	typ := i.Type
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// %s %s, generated from its document by heron's\n// scripts/sparrow-import; edit it as source.\n\n", i.Name, i.Version)
	buf.WriteString("import(\"std/types@2\", \"std/sparrow@2\")\n")
	for _, f := range includes {
		fmt.Fprintf(&buf, "include(%s)\n", strconv.Quote("../"+f))
	}
	type entry struct {
		name, kind, flags, wire string
		id                      uint64
		anns                    []string
	}
	type block struct {
		api, name string
		id        uint64
		entries   []entry
		anns      []string
	}
	var blocks []block
	apis := map[string]bool{}
	for _, s := range i.Services {
		api, err := snake(strings.ToLower(s.Name[:1]) + s.Name[1:])
		if err != nil {
			return nil, fmt.Errorf("service %s: %v", s.Name, err)
		}
		if apis[api] {
			return nil, fmt.Errorf("two services are %s", api)
		}
		apis[api] = true
		buf.WriteByte('\n')
		if err := doc(&buf, "", s.Annotations); err != nil {
			return nil, fmt.Errorf("service %s: %v", s.Name, err)
		}
		fmt.Fprintf(&buf, "%s: service {\n", api)
		bl := block{api: api, name: s.Name, id: s.ID}
		for _, k := range others(s.Annotations) {
			v, err := literal(s.Annotations[k])
			if err != nil {
				return nil, fmt.Errorf("service %s: %v", s.Name, err)
			}
			bl.anns = append(bl.anns, fmt.Sprintf("annotation(%s, %s)", strconv.Quote(k), v))
		}
		for _, m := range s.Methods {
			if len(m.Errors) > 0 {
				return nil, fmt.Errorf("method %s has error sigils, which the import doesn't write yet", m.Name)
			}
			n, err := snake(m.Name)
			if err != nil {
				return nil, fmt.Errorf("method %s: %v", m.Name, err)
			}
			wire := ""
			if reserved[n] {
				// A call can't be named by a reserved word: the entry names
				// the method instead.
				n, wire = n+"_op", m.Name
			}
			var flags []string
			if m.Flags&schema.MethodIdempotent != 0 {
				flags = append(flags, "idempotent")
			}
			if m.Flags&schema.MethodShared != 0 {
				flags = append(flags, "shared")
			}
			byteStream := m.Input.Kind == schema.RefByteStream || m.Output.Kind == schema.RefByteStream
			var param string
			switch m.Input.Kind {
			case schema.RefNamed, schema.RefList, schema.RefMap, schema.RefOptional:
				if m.Input.Kind != schema.RefNamed || m.Input.ID != schema.TypeUnit {
					r, err := w.ref(m.Input, typ)
					if err != nil {
						return nil, fmt.Errorf("method %s: %v", m.Name, err)
					}
					if byteStream && m.Input.ID == schema.TypeBytes {
						return nil, fmt.Errorf("method %s takes bytes beside a byte stream", m.Name)
					}
					param, flags = "request: "+r, append(flags, "unwrap")
				}
			case schema.RefStream:
				r, err := w.ref(*m.Input.Elem, typ)
				if err != nil {
					return nil, fmt.Errorf("method %s: %v", m.Name, err)
				}
				param = "request: Stream(" + r + ")"
			case schema.RefByteStream:
				param = "data: Bytes"
			default:
				return nil, fmt.Errorf("method %s takes a %v", m.Name, m.Input.Kind)
			}
			var result string
			switch m.Output.Kind {
			case schema.RefNamed, schema.RefList, schema.RefMap, schema.RefOptional:
				if m.Output.Kind != schema.RefNamed || m.Output.ID != schema.TypeUnit {
					if byteStream && m.Output.ID == schema.TypeBytes {
						return nil, fmt.Errorf("method %s returns bytes beside a byte stream", m.Name)
					}
					r, err := w.ref(m.Output, typ)
					if err != nil {
						return nil, fmt.Errorf("method %s: %v", m.Name, err)
					}
					result = "(" + r + ")"
				}
			case schema.RefStream:
				r, err := w.ref(*m.Output.Elem, typ)
				if err != nil {
					return nil, fmt.Errorf("method %s: %v", m.Name, err)
				}
				result = "(Stream(" + r + "))"
			case schema.RefByteStream:
				result = "(Bytes)"
			default:
				return nil, fmt.Errorf("method %s returns a %v", m.Name, m.Output.Kind)
			}
			if byteStream {
				flags = append(flags, "byte_stream")
			}
			if err := doc(&buf, "  ", m.Annotations); err != nil {
				return nil, fmt.Errorf("method %s: %v", m.Name, err)
			}
			kind := "call" + result
			if m.Flags&schema.MethodNotification != 0 {
				if result != "" {
					return nil, fmt.Errorf("notification %s has a result", m.Name)
				}
				kind = "notification"
			}
			fmt.Fprintf(&buf, "  %s(%s): %s\n", n, param, kind)
			e := entry{name: n, kind: "method", id: m.ID, wire: wire}
			if m.Flags&schema.MethodNotification != 0 {
				e.kind = "notification"
			}
			if len(flags) > 0 {
				e.flags = "<" + strings.Join(flags, ", ") + ">"
			}
			for _, k := range others(m.Annotations) {
				v, err := literal(m.Annotations[k])
				if err != nil {
					return nil, fmt.Errorf("method %s: %v", m.Name, err)
				}
				e.anns = append(e.anns, fmt.Sprintf("annotation(%s, %s)", strconv.Quote(k), v))
			}
			bl.entries = append(bl.entries, e)
		}
		buf.WriteString("}\n")
		blocks = append(blocks, bl)
	}
	var typeEntries []string
	for k := range i.Types {
		t := &i.Types[k]
		if !inLib(ranges, t.ID) {
			if err := w.typeDecl(&buf, t, i.Sigil, typ); err != nil {
				return nil, err
			}
		}
		var e string
		switch t.Kind {
		case schema.KindStruct:
			e = fmt.Sprintf("%s = struct(%d)", t.Name, t.ID)
		case schema.KindUnion:
			e = fmt.Sprintf("%s = union(%d)", t.Name, t.ID)
		case schema.KindAlias:
			e = fmt.Sprintf("%s = alias(%d)", t.Name, t.ID)
		case schema.KindEnum:
			var ss []string
			for _, v := range t.Values {
				ss = append(ss, strconv.FormatUint(v, 10))
			}
			e = fmt.Sprintf("%s = enum(%d, sigils = [%s])", t.Name, t.ID, strings.Join(ss, ", "))
		}
		if t.Flags&^schema.StructSparse != 0 {
			return nil, fmt.Errorf("type %s has flags %#x", t.Name, t.Flags)
		}
		var body []string
		for _, k := range others(t.Annotations) {
			v, err := literal(t.Annotations[k])
			if err != nil {
				return nil, fmt.Errorf("type %s: %v", t.Name, err)
			}
			body = append(body, fmt.Sprintf("    annotation(%s, %s)", strconv.Quote(k), v))
		}
		tombs, err := w.tombstones(t, typ)
		if err != nil {
			return nil, err
		}
		body = append(body, tombs...)
		if len(body) > 0 {
			e += " {\n" + strings.Join(body, "\n") + "\n  }"
		}
		typeEntries = append(typeEntries, e)
		if t.Flags&schema.StructSparse != 0 {
			typeEntries = append(typeEntries, "sparse("+t.Name+")")
		}
	}
	for _, s := range i.Sigils {
		if s.Kind != schema.SigilEnumValue {
			return nil, fmt.Errorf("sigil %s is an error code or a symbol, which the import doesn't write yet", s.Name)
		}
	}
	node := strings.NewReplacer(".", "_", "-", "_").Replace(i.Name) + "_v" + strings.SplitN(i.Version, ".", 2)[0]
	fmt.Fprintf(&buf, "\n%s: sparrow.interface(%s, version = %s, case = camel, doc_key = %s) {\n", node, strconv.Quote(i.Name), strconv.Quote(i.Version), strconv.Quote(docKey))
	for _, bl := range blocks {
		fmt.Fprintf(&buf, "  service(%s, id = %d, name = %s) {\n", bl.api, bl.id, strconv.Quote(bl.name))
		for _, a := range bl.anns {
			fmt.Fprintf(&buf, "    %s\n", a)
		}
		for _, e := range bl.entries {
			args := strconv.FormatUint(e.id, 10)
			if e.wire != "" {
				args += ", name = " + strconv.Quote(e.wire)
			}
			if len(e.anns) == 0 {
				fmt.Fprintf(&buf, "    %s = %s%s(%s)\n", e.name, e.kind, e.flags, args)
				continue
			}
			fmt.Fprintf(&buf, "    %s = %s%s(%s) {\n", e.name, e.kind, e.flags, args)
			for _, a := range e.anns {
				fmt.Fprintf(&buf, "      %s\n", a)
			}
			buf.WriteString("    }\n")
		}
		buf.WriteString("  }\n")
	}
	if len(typeEntries) > 0 {
		buf.WriteByte('\n')
	}
	for _, e := range typeEntries {
		fmt.Fprintf(&buf, "  %s\n", e)
	}
	buf.WriteString("}\n")
	return buf.Bytes(), nil
}
