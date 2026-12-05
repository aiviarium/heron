package rpc_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/rpc"
	schema "github.com/aiviarium/heron/internal/core/rpc/sparrowschema"
)

func sparrowMethod(t *testing.T, m *rpc.Model, name string) *rpc.SparrowMethod {
	t.Helper()
	for _, f := range m.Facets {
		for _, s := range f.Services {
			for _, me := range s.Methods {
				if me.Name == name {
					return me
				}
			}
		}
	}
	t.Fatalf("no Sparrow method %s", name)
	return nil
}

func sparrowType(t *testing.T, f *rpc.SparrowFacet, name string) *rpc.SparrowType {
	t.Helper()
	for _, x := range f.Types {
		if x.Name == name {
			return x
		}
	}
	t.Fatalf("facet %s has no type %s", f.Name, name)
	return nil
}

func sparrowField(t *testing.T, x *rpc.SparrowType, name string) *rpc.SparrowField {
	t.Helper()
	for _, f := range x.Fields {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("%s has no field %s", x.Name, name)
	return nil
}

// adminHashes are the hashes the pinned admin.json gives the interface
// document of sparrow.hub.admin v1 and the facet that implements it.
func adminHashes(t *testing.T) (iface, facet string) {
	t.Helper()
	return adminHashesAt(t, "sparrow-6b3e747")
}

func adminHashesAt(t *testing.T, vectors string) (iface, facet string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("sparrowschema", "testdata", vectors, "admin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Vectors []struct {
			Name      string `json:"name"`
			Hash      string `json:"hash"`
			FacetHash string `json:"facet_hash"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, v := range doc.Vectors {
		switch v.Name {
		case "admin/interface":
			iface = v.Hash
		case "admin/facet":
			facet = v.FacetHash
		}
	}
	if iface == "" || facet == "" {
		t.Fatal("admin.json has no admin/interface hash or admin/facet facet_hash")
	}
	return iface, facet
}

// The design doc's sparrow.hub.admin example, written as it stands: the
// contract, the interface with every id, and the facet that implements it.
// Its interface hash and facet hash are the pinned vectors'.
func TestSparrowHubAdmin(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "hub_admin", "index.heron"))
	if err != nil {
		t.Fatal(err)
	}
	m, res := build(t, map[string]string{"index.heron": string(src)})
	if res.Diags.HasErrors() {
		t.Fatalf("%s", diags(res))
	}
	wantIface, wantFacet := adminHashes(t)
	if len(m.Interfaces) != 1 || len(m.Facets) != 1 {
		t.Fatalf("interfaces %d, facets %d", len(m.Interfaces), len(m.Facets))
	}
	in, f := m.Interfaces[0], m.Facets[0]
	if in.IfaceDef == nil || in.HashHex() != wantIface {
		t.Errorf("interface hash %s, want %s", in.HashHex(), wantIface)
	}
	if f.Def == nil || f.HashHex() != wantFacet {
		t.Errorf("facet hash %s, want %s", f.HashHex(), wantFacet)
	}
	if f.Implements != in || m.SparrowInterfaceByName("sparrow.hub.admin") != in || m.SparrowFacetByName("sparrow.hub.admin") != f {
		t.Error("lookups")
	}
	if err := f.Def.Validate(); err != nil {
		t.Error(err)
	}
	commit := sparrowMethod(t, m, "commit")
	if commit.Input.String() != "CommitRequest" || commit.Output.String() != "uint" || commit.ID != 2 {
		t.Errorf("an unwrapped input: %d %s %s", commit.ID, commit.Input, commit.Output)
	}
	if get := sparrowMethod(t, m, "get"); get.Input.String() != "unit" || get.Flags() != schema.MethodIdempotent {
		t.Errorf("no parameters is unit: %s %v", get.Input, get.FlagNames())
	}
	if w := sparrowMethod(t, m, "watch"); w.Shape() != "server" || w.Flags() != schema.MethodOutputEnd {
		t.Errorf("watch: %s %v", w.Shape(), w.FlagNames())
	}
	if sparrowMethod(t, m, "setSecret").Name != "setSecret" {
		t.Error("camel case")
	}
	var details *rpc.Error
	for i, e := range commit.Errors {
		if e.Node.Name == "InvalidConfig" {
			details = &commit.Errors[i]
		}
	}
	if details == nil || details.Sparrow != "failed_precondition" || details.SparrowDetails == nil || details.SparrowDetails.String() != "Problems" || details.SparrowDetailsMember != "problems" {
		t.Errorf("details = problems: %+v", details)
	}
	if p := sparrowType(t, in, "Problems"); p.Kind != schema.KindAlias || p.ID != 72 || p.Target.String() != "list<Problem>" {
		t.Errorf("an alias: %+v", p)
	}
	if st := sparrowType(t, in, "NodeState"); st.ID != 79 || len(st.Values) != 4 || st.Values[0].ID != 67 {
		t.Errorf("an enum's sigils: %+v", st.Values)
	}
	if v, ok := f.MethodAnnotations["sparrow.level"]; !ok || v != "manage" {
		t.Errorf("method annotations: %v", f.MethodAnnotations)
	}
	for _, s := range f.Def.Services {
		for _, me := range s.Methods {
			if me.Annotations["sparrow.level"] != "manage" {
				t.Errorf("%s lacks the method annotation", me.Name)
			}
		}
	}
}

const notesSrc = `import("std/types@2", "std/sparrow@2")

notes: service {
  @throws(NoteNotFound)
  get_note(id: String): call(Note)

  @throws(InvalidNote)
  create_note(draft: Draft): call(Note)

  @throws(InvalidNote)
  import_markdown(text: String): call(Note)

  @throws(NoteNotFound)
  delete_note(id: String): call

  @throws(NoteNotFound)
  watch_note(id: String): call(Stream(NoteChange))

  export_all(): call(Bytes)

  upload_archive(data: Bytes): call(u64)

  log_view(id: String): notification
}

Note: type {
  id: String
  title: String
  updated_at: Timestamp
}

Draft: type {
  title: String
  body?: String
}

NoteChange: union {
  edited: Note
  deleted: Deleted
}

Deleted: type {
  id: String
}

NoteNotFound: error(404) {
  title = "No note has the id {id}."
  id: String
}

InvalidNote: error(422) {
  title = "{reason}"
  reason: String
}

acme_notes: sparrow.facet("acme.notes", version = "1.0.0", case = camel) {
  server("wss://notes.example.com/sparrow")
  gateway("/sparrow/call")

  service(notes, name = "Notes") {
    get_note        = method<idempotent>()
    create_note     = method<unwrap>()
    import_markdown = method<unwrap>()
    watch_note      = method<shared>()
    export_all      = method<byte_stream>()
    upload_archive  = method<byte_stream, unwrap>()
    delete_note     = method()
    log_view        = notification()
  }

  Note = struct {
    /// Dropped from the contract after 1.0.0; its slot stays.
    removed(pinned?: Bool, after = updated_at)
  }

  code(InvalidNote, invalid_argument)
  sigil(NoteNotFound)
}
`

// A facet with ids in the order written: types by declaration, then the
// inputs in method order; methods in entry order; camel names, unwrapped
// inputs, byte streams, a notification, a tombstone, a core code and a
// sigil of its own.
func TestSparrowNotes(t *testing.T) {
	m, res := build(t, map[string]string{"index.heron": notesSrc})
	if res.Diags.HasErrors() {
		t.Fatalf("%s", diags(res))
	}
	f := m.Facets[0]
	if f.Name != "acme.notes" || f.ID != schema.FirstFreeFacet || !f.Camel || f.Gateway != "/sparrow/call" || len(f.Servers) != 1 || f.Services[0].Name != "Notes" {
		t.Fatalf("facet: %+v", f)
	}
	if len(f.Hash) != schema.HashLen || f.Hash[0] != schema.HashAlgSHA256 {
		t.Fatalf("the facet isn't built: %v", m.Diags)
	}
	if err := f.Def.Validate(); err != nil {
		t.Error(err)
	}
	if h, _ := f.Def.Hash(); !bytes.Equal(h, f.Hash) || f.HashHex() != hex.EncodeToString(h) {
		t.Error("hash")
	}
	var order []string
	for _, x := range f.Types {
		order = append(order, x.Name)
	}
	if got := strings.Join(order, ","); got != "Note,Draft,NoteChange,Deleted,NoteNotFound,InvalidNote,GetNoteInput,WatchNoteInput,DeleteNoteInput,LogViewInput" {
		t.Errorf("type order: %s", got)
	}
	for i, x := range f.Types {
		if x.ID != uint64(64+i) {
			t.Errorf("%s has id %d, want %d", x.Name, x.ID, 64+i)
		}
	}
	for name, want := range map[string]struct {
		id    uint64
		shape string
		flags string
		in    string
		out   string
	}{
		"getNote":        {0, "unary", "idempotent", "GetNoteInput", "Note"},
		"createNote":     {1, "unary", "", "Draft", "Note"},
		"importMarkdown": {2, "unary", "", "string", "Note"},
		"watchNote":      {3, "server", "shared,output_end", "WatchNoteInput", "stream<NoteChange>"},
		"exportAll":      {4, "download", "output_end", "unit", "bytestream"},
		"uploadArchive":  {5, "upload", "input_end", "bytestream", "uint"},
		"deleteNote":     {6, "unary", "", "DeleteNoteInput", "unit"},
		"logView":        {7, "notification", "notification", "LogViewInput", "unit"},
	} {
		me := sparrowMethod(t, m, name)
		if me.ID != want.id || me.Shape() != want.shape || strings.Join(me.FlagNames(), ",") != want.flags || me.Input.String() != want.in || me.Output.String() != want.out {
			t.Errorf("%s: %d %s %v %s %s", name, me.ID, me.Shape(), me.FlagNames(), me.Input, me.Output)
		}
	}
	note := sparrowType(t, f, "Note")
	if p := sparrowField(t, note, "pinned"); !p.Removed || !p.Optional || p.Tag != 3 || p.Type.String() != "bool" {
		t.Errorf("a tombstone: %+v", p)
	}
	if d := f.Def.Type(note.ID); d == nil || !d.Fields[3].Removed() {
		t.Error("the tombstone's flag")
	}
	if x := sparrowField(t, note, "updatedAt"); x.Type.String() != "timestamp" {
		t.Errorf("updatedAt: %s", x.Type)
	}
	if x := sparrowField(t, sparrowType(t, f, "Draft"), "body"); !x.Optional || x.Type.String() != "string" {
		t.Errorf("an optional field: %+v", x)
	}
	if d := sparrowType(t, f, "NoteChange"); d.Kind != schema.KindUnion || d.Fields[1].Tag != 1 {
		t.Errorf("a union: %+v", d)
	}
	get := sparrowMethod(t, m, "getNote")
	if e := get.Errors[0]; e.Sparrow != "" || e.SparrowSigil == nil || e.SparrowSigil.ID != 64 || e.SparrowSigil.Kind != schema.SigilError {
		t.Errorf("a sigil of its own: %+v", e)
	}
	if got := get.ErrorSigils(); len(got) != 1 || got[0] != 64 {
		t.Errorf("errors: %v", got)
	}
	if e := sparrowMethod(t, m, "createNote").Errors[0]; e.Sparrow != "invalid_argument" || !e.SparrowExplicit {
		t.Errorf("a core code: %+v", e)
	}
	if m.SparrowMethod(get.Op) != get || m.SparrowServiceOf(f.Services[0].API) != f.Services[0] || m.SparrowTypeOf(note.Node) != note {
		t.Error("lookups")
	}
	if code, ok := rpc.SparrowCode("not_found"); !ok || code != 5 {
		t.Error("not_found is 5")
	}
}

// The parcels example: a facet over the shared example tree.
func TestSparrowParcels(t *testing.T) {
	m, _ := parcels(t)
	if len(m.Facets) != 1 {
		t.Fatalf("facets: %d", len(m.Facets))
	}
	f := m.Facets[0]
	if f.Name != "acme.parcels" || f.Version != "1.0.0" || f.Def == nil || f.Gateway != "/sparrow/call" {
		t.Fatalf("facet: %+v %v", f, m.Diags)
	}
	if x := sparrowField(t, sparrowType(t, f, "Parcel"), "volumeCm3"); !x.Removed {
		t.Errorf("volume_cm3 keeps its slot: %+v", x)
	}
	if up := sparrowMethod(t, m, "uploadScans"); up.Shape() != "client" || strings.Join(up.FlagNames(), ",") != "input_end" {
		t.Errorf("uploadScans: %s %v", up.Shape(), up.FlagNames())
	}
	if nav := sparrowMethod(t, m, "navigate"); nav.Shape() != "bidi" {
		t.Errorf("navigate: %s", nav.Shape())
	}
}

const shead = "import(\"std/types@2\", \"std/sparrow@2\")\n"

// The rows of the design doc's drift table that the other tests leave out:
// dynamic, uuid, symbol, alias definitions, annotations and sparse
// structs.
func TestSparrowDrift(t *testing.T) {
	m, res := build(t, map[string]string{"index.heron": shead + `
shop: service {
  get(id: Uuid): call(Item)
  tags(): call(Tags)
}

Item: type {
  data: Any
  attrs: Object
  kind: sparrow.Symbol
}

Tags = List(String)

f: sparrow.facet("acme.shop") {
  annotation("acme.owner", "shop-team")
  service(shop) {
    get = method() {
      annotation("acme.cost", 3)
    }
    tags = method()
  }
  Item = struct {
    annotation("acme.table", "items")
  }
  sparse(Item)
  symbol("acme.red")
}
`})
	if res.Diags.HasErrors() {
		t.Fatalf("%s", diags(res))
	}
	f := m.Facets[0]
	if f.Def == nil {
		t.Fatalf("not built: %v", m.Diags)
	}
	item := sparrowType(t, f, "Item")
	for name, want := range map[string]string{"data": "dynamic", "attrs": "map<string, dynamic>", "kind": "symbol"} {
		if x := sparrowField(t, item, name); x.Type.String() != want {
			t.Errorf("%s: %s, want %s", name, x.Type, want)
		}
	}
	if !item.Sparse || f.Def.Type(item.ID).Flags == 0 {
		t.Error("sparse")
	}
	if item.Annotations["acme.table"] != "items" || f.Def.Type(item.ID).Annotations["acme.table"] != "items" {
		t.Errorf("a type's annotations: %v", item.Annotations)
	}
	if f.Def.Annotations["acme.owner"] != "shop-team" {
		t.Errorf("the facet's annotations: %v", f.Def.Annotations)
	}
	get := sparrowMethod(t, m, "get")
	if sparrowField(t, get.InputType, "id").Type.String() != "uuid" {
		t.Error("Uuid is uuid")
	}
	if me, _ := f.Def.Method(get.ID); me == nil || me.Annotations["acme.cost"] != uint64(3) {
		t.Errorf("a method's annotations: %+v", me)
	}
	tags := sparrowType(t, f, "Tags")
	if tags.Kind != schema.KindAlias || tags.Target.String() != "list<string>" || sparrowMethod(t, m, "tags").Output.String() != "Tags" {
		t.Errorf("an alias: %+v", tags)
	}
	if len(f.Sigils) != 1 || f.Sigils[0].Name != "acme.red" || f.Sigils[0].Kind != schema.SigilSymbol || f.Sigils[0].ID != 64 {
		t.Errorf("a symbol: %+v", f.Sigils)
	}
}

// A member flagged <deprecated> is a field with flag 0x2, the drift
// table's deprecated row.
func TestSparrowDeprecatedField(t *testing.T) {
	m, res := build(t, map[string]string{"index.heron": "import(\"std/types@2\", \"std/sparrow@2\", \"std/spec@1\")\n" + `
shop: service {
  get(id: String): call(Item)
}

Item: type {
  name: String
  label<deprecated>?: String
}

f: sparrow.facet("acme.shop") {
  service(shop) {
    get = method()
  }
}
`})
	if res.Diags.HasErrors() {
		t.Fatalf("%s", diags(res))
	}
	f := m.Facets[0]
	if f.Def == nil {
		t.Fatalf("not built: %v", m.Diags)
	}
	item := sparrowType(t, f, "Item")
	if sparrowField(t, item, "name").Deprecated || !sparrowField(t, item, "label").Deprecated {
		t.Fatal("only label is deprecated")
	}
	d := f.Def.Type(item.ID)
	if d.Fields[0].Flags&schema.FieldDeprecated != 0 || d.Fields[1].Flags&schema.FieldDeprecated == 0 {
		t.Errorf("flags: %d, %d", d.Fields[0].Flags, d.Fields[1].Flags)
	}
}

// What the checker reports about Sparrow facets and interfaces.
func TestSparrowDiagnostics(t *testing.T) {
	svc := "x: service {\n  a(): call\n}\n"
	for src, want := range map[string]string{
		svc + "f: sparrow.facet(\"Acme_Parcels\") {\n  service(x) {\n    a = method()\n  }\n}\n":                                                                                                         "Acme_Parcels isn't a valid facet name",
		svc + "f: sparrow.facet(\"x\", version = \"one\") {\n  service(x) {\n    a = method()\n  }\n}\n":                                                                                                 "one isn't a version",
		svc + "f: sparrow.facet(\"f\") {\n  service(x) {\n    a = method()\n  }\n}\ng: sparrow.facet(\"f\") {\n  service(x) {\n    a = method()\n  }\n}\n":                                               "g is facet f, which f already is: a facet is declared once",
		svc + "f: sparrow.facet(\"x\") {\n  service(x) {\n    a = method(1)\n  }\n}\n":                                                                                                                   "has an id, which only a sparrow.interface writes: facet x gives its ids in the order written",
		svc + "f: sparrow.interface(\"x\") {\n  service(x, id = 0) {\n    a = method()\n  }\n}\n":                                                                                                        "method a has no id: an interface writes every id, as a = method(0)",
		svc + "f: sparrow.interface(\"x\") {\n  service(x) {\n    a = method(0)\n  }\n}\n":                                                                                                               "service X has no id: an interface writes every id, as service(x, id = 0)",
		svc + "f: sparrow.interface(\"x\") {\n  service(x, id = 0) {\n    a = method(-1)\n  }\n}\n":                                                                                                      "-1 can't be the id of",
		svc + "f: sparrow.interface(\"x\") {\n  service(x, id = 0) {\n    a = method(9007199254740992)\n  }\n}\n":                                                                                        "a Sparrow message holds no integer above 2^53 - 1",
		"x: service {\n  a(t: T): call\n}\nT: type {\n  b: String\n}\nf: sparrow.interface(\"x\") {\n  service(x, id = 0) {\n    a = method(0)\n  }\n}\n":                                                "interface x reaches T, which has no id: write T = struct(N) in its body",
		"x: service {\n  a(s: Stream(String), b: String): call\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n}\n":                                                                "a streams from the client, so b has no place in its call",
		svc + "f: sparrow.facet(\"x\") {\n  service(x) {\n    a = method<unwrap>()\n  }\n}\n":                                                                                                            "a takes no parameters, so its input is unit and there's nothing to unwrap",
		"x: service {\n  a(p: String, q: String): call\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method<unwrap>()\n  }\n}\n":                                                                "a takes 2 parameters, so unwrap has no single parameter",
		"x: service {\n  a(p: String): call(String)\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method<byte_stream>()\n  }\n}\n":                                                              "a is a byte_stream method, but neither its one parameter nor its result is Bytes",
		"x: service {\n  a(t: String | Int): call\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n}\n":                                                                             "has no Sparrow form: a union expression other than T | Null",
		"x: service {\n  @throws(E)\n  a(): call(String)\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n  code(E, not_found)\n  sigil(E)\n}\nE: error(500) {}\n":                  "E has a core code, code(not_found), and a sigil of its own",
		"x: service {\n  @throws(E)\n  a(): call(String)\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n  code(E, protocol_error)\n}\nE: error(500) {}\n":                         "an error is answered with a code from cancelled to unauthenticated",
		"x: service {\n  @throws(E)\n  a(): call(String)\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n  code(E, aborted, details = nope)\n}\nE: error(409) {\n  b: String\n}\n": "E has no member nope to send as its details",
		"x: service {\n  a(t: T): call\n}\nT: type {\n  b: String\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n  T = struct {\n    removed(b: String, after = b)\n  }\n}\n":     "T still has b",
		"x: service {\n  a(t: T): call\n}\nT: type {\n  b: String\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n  T = struct {\n    removed(c: String, after = z)\n  }\n}\n":     "T has no member z to keep removed(c) after",
		"x: service {\n  a(t: T): call\n}\nT: type {\n  b: String\n}\nf: sparrow.facet(\"x\") {\n  service(x) {\n    a = method()\n  }\n  removed(Gone)\n}\n":                                            "has no type or sigil Gone",
	} {
		_, res := build(t, map[string]string{"index.heron": shead + src})
		if got := diags(res); !strings.Contains(got, want) {
			t.Errorf("%q:\ngot  %q\nwant %q", src, got, want)
		}
	}
}

// writeTree writes files to a folder and checks its index.heron.
func writeTree(t *testing.T, dir string, files map[string]string) (*rpc.Model, *check.Result) {
	t.Helper()
	for name, src := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	res := check.NewSession().Check(id)
	return rpc.Build(res.Tree, res.Checker), res
}

// sparrow.lock records the released facets, and the checker compares each
// facet with its entry: a field dropped without a tombstone and methods
// reordered are reported; the tombstone and a new version are not.
func TestSparrowRelease(t *testing.T) {
	dir := t.TempDir()
	m, res := writeTree(t, dir, map[string]string{"index.heron": notesSrc})
	if res.Diags.HasErrors() {
		t.Fatalf("%s", diags(res))
	}
	lock, err := m.SparrowLockFor()
	if err != nil || lock == nil {
		t.Fatalf("lock: %v", err)
	}
	for _, want := range []string{`"//": "Written by heron generate sparrow`, `"name": "acme.notes"`, `"version": "1.0.0"`, `"hash": "` + m.Facets[0].HashHex() + `"`} {
		if !strings.Contains(string(lock), want) {
			t.Errorf("missing %s in\n%s", want, lock)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, rpc.SparrowLockFile), lock, 0o644); err != nil {
		t.Fatal(err)
	}
	same, _ := writeTree(t, dir, nil)
	if len(same.Lints) != 0 || same.Facets[0].Released == nil {
		t.Errorf("the released version itself: %v", same.Lints)
	}
	// Draft loses body; watch_note moves after delete_note.
	changed := strings.Replace(notesSrc, "  title: String\n  body?: String\n", "  title: String\n", 1)
	changed = strings.Replace(changed, "    watch_note      = method<shared>()\n", "", 1)
	changed = strings.Replace(changed, "    delete_note     = method()\n", "    delete_note     = method()\n    watch_note      = method<shared>()\n", 1)
	m2, res := writeTree(t, dir, map[string]string{"index.heron": changed})
	if res.Diags.HasErrors() {
		t.Fatalf("%s", diags(res))
	}
	var got []string
	for _, l := range m2.Lints {
		if l.Lint == "sparrow-release" {
			got = append(got, l.Message)
		}
	}
	all := strings.Join(got, "\n")
	for _, want := range []string{
		"Draft lost body, a field of the released 1.0.0, without a tombstone, so the fields after it would move: keep its slot with removed(body: …, after = title) in Draft = struct { … }",
		"the method order of Notes changed against the released 1.0.0, so method ids would shift: watchNote was method 3 and is 6 now",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in\n%s", want, all)
		}
	}
	// A tombstone keeps the slot; a new version is a new release.
	kept := strings.Replace(changed, "  Note = struct {", "  Draft = struct {\n    removed(body?: String, after = title)\n  }\n\n  Note = struct {", 1)
	m3, _ := writeTree(t, dir, map[string]string{"index.heron": kept})
	for _, l := range m3.Lints {
		if strings.Contains(l.Message, "Draft lost body") {
			t.Errorf("the tombstone: %s", l.Message)
		}
	}
	bumped := strings.Replace(changed, `version = "1.0.0"`, `version = "2.0.0"`, 1)
	m4, _ := writeTree(t, dir, map[string]string{"index.heron": bumped})
	if len(m4.Lints) != 0 {
		t.Errorf("a new version: %v", m4.Lints)
	}
	l4, _ := m4.SparrowLockFor()
	if !strings.Contains(string(l4), `"version": "2.0.0"`) {
		t.Errorf("the lock takes the new version:\n%s", l4)
	}
}

// The generated files: each facet's canonical CBOR, which decodes to the
// facet and hashes to its hash, its readable form, each interface, and the
// schema.
func TestSparrowFiles(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "hub_admin", "index.heron"))
	if err != nil {
		t.Fatal(err)
	}
	m, _ := build(t, map[string]string{"index.heron": string(src)})
	files, err := m.SparrowFiles()
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string][]byte{}
	var paths []string
	for _, f := range files {
		byPath[f.Path] = f.Content
		paths = append(paths, f.Path)
	}
	if strings.Join(paths, ",") != "sparrow.hub.admin.interface.sparrow,sparrow.hub.admin.interface.json,sparrow.hub.admin.sparrow,sparrow.hub.admin.json,schema.sparrow,schema.json" {
		t.Fatalf("files: %v", paths)
	}
	in, err := schema.DecodeInterface(byPath["sparrow.hub.admin.interface.sparrow"])
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := in.Hash(); !bytes.Equal(h, m.Interfaces[0].Hash) {
		t.Error("the interface file doesn't hash to the interface's hash")
	}
	f, err := schema.DecodeFacet(byPath["sparrow.hub.admin.sparrow"])
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := f.Hash(); !bytes.Equal(h, m.Facets[0].Hash) {
		t.Error("the file doesn't hash to the facet's hash")
	}
	if canon, _ := f.CanonicalBytes(); !bytes.Equal(canon, byPath["sparrow.hub.admin.sparrow"]) {
		t.Error("the file isn't canonical")
	}
	s, err := schema.DecodeSchema(byPath["schema.sparrow"])
	if err != nil || s.Validate() != nil || len(s.Facets) != 1 {
		t.Fatalf("schema: %v", err)
	}
	sh, _ := s.Hash()
	j := string(byPath["sparrow.hub.admin.json"])
	for _, want := range []string{`"name": "sparrow.hub.admin"`, `"hash": "` + m.Facets[0].HashHex() + `"`, `"name": "setSecret"`, `"output": "stream<Event>"`, `"kind": "alias"`} {
		if !strings.Contains(j, want) {
			t.Errorf("missing %s in\n%s", want, j)
		}
	}
	if !strings.Contains(string(byPath["schema.json"]), hex.EncodeToString(sh)) {
		t.Error("schema.json lacks the schema hash")
	}
}

// codeEnum reads a constant enum's values, name to number, from a tree or
// from the package of it named pkg.
func codeEnum(tr *resolve.Tree, pkg, name string) map[string]uint64 {
	for _, p := range tr.Imports {
		if p.Name == pkg {
			tr = p.Tree
		}
	}
	out := map[string]uint64{}
	tr.Walk(func(n *resolve.Node) {
		if n.Name != name || len(out) > 0 {
			return
		}
		for _, c := range n.Children {
			if c.Value == nil {
				continue
			}
			var v uint64
			if err := json.Unmarshal([]byte(c.Value.Syntax().Text()), &v); err == nil {
				out[c.Name] = v
			}
		}
	})
	return out
}

// std/sparrow keeps its own copy of the core status codes, which must be
// the table sparrowschema carries.
func TestSparrowCodes(t *testing.T) {
	_, res := build(t, map[string]string{"index.heron": shead})
	got := codeEnum(res.Tree, "std/sparrow", "Code")
	if len(got) != len(schema.StatusCodes) {
		t.Fatalf("std/sparrow has %d codes, sparrowschema %d", len(got), len(schema.StatusCodes))
	}
	for _, c := range schema.StatusCodes {
		if v, ok := got[c.Name]; !ok || v != c.Code {
			t.Errorf("%s: std/sparrow has %d (%v), the table %d", c.Name, v, ok, c.Code)
		}
	}
}

// With doc_key, each doc comment is the element's annotation under that
// key, as plain text with its escapes resolved; a tombstone keeps its doc,
// and a sparrow.ByteStream field is a byte stream.
func TestSparrowDocKey(t *testing.T) {
	m, res := build(t, map[string]string{"index.heron": `import("std/types@2", "std/sparrow@2")

/// Files.
files: service {
  /// Uploads one, as user:\<sub>.
  put(request: Upload): call
}

/// An upload.
Upload: type {
  /// Its name.
  name: String
  data: sparrow.ByteStream
}

files_v1: sparrow.interface("acme.files", version = "1.0.0", case = camel, doc_key = "doc") {
  service(files, id = 0, name = "Files") {
    put = method<unwrap>(0)
  }
  Upload = struct(64) {
    /// What it was.
    removed(kind?: String, after = name)
  }
}
`})
	if res.Diags.HasErrors() {
		t.Fatalf("%s", diags(res))
	}
	in := m.SparrowInterfaceByName("acme.files")
	if in == nil || in.IfaceDef == nil {
		t.Fatal("no interface")
	}
	d := in.IfaceDef
	if got := d.Services[0].Annotations["doc"]; got != "Files." {
		t.Errorf("service doc %v", got)
	}
	if got := d.Services[0].Methods[0].Annotations["doc"]; got != "Uploads one, as user:<sub>." {
		t.Errorf("method doc %v", got)
	}
	up := d.Type(64)
	if up == nil || up.Annotations["doc"] != "An upload." || len(up.Fields) != 3 {
		t.Fatalf("type %+v", up)
	}
	if got := up.Fields[0].Annotations["doc"]; got != "Its name." {
		t.Errorf("field doc %v", got)
	}
	if got := up.Fields[1]; !got.Removed() || got.Annotations["doc"] != "What it was." {
		t.Errorf("tombstone %+v", got)
	}
	if _, ok := up.Fields[2].Annotations["doc"]; ok || up.Fields[2].Type.Kind != schema.RefByteStream {
		t.Errorf("byte stream field %+v", up.Fields[2])
	}
}
