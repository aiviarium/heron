package sparrowschema

import (
	"bytes"
	"testing"
)

// hubAdmin writes sparrow.hub.admin v1 as the design doc's
// sparrow.interface binding does: the service, then the types in the order
// the contract declares them, names in camel case. With fixed, every id is
// written as the binding writes it; without, the Builder assigns them in
// the order written.
func hubAdmin(t *testing.T, fixed bool) *Builder {
	t.Helper()
	b := NewBuilder("sparrow.hub.admin", "1.0.0")
	var svc *ServiceBuilder
	if fixed {
		svc = b.ServiceAt(0, "Admin")
	} else {
		svc = b.Service("Admin")
	}
	next := FirstFreeType
	typ := func(kind TypeKind, name string) *TypeDef {
		defer func() { next++ }()
		if fixed {
			return b.TypeAt(next, kind, name)
		}
		return b.Type(kind, name)
	}
	enum := func(name string, sigils []uint64, values ...string) *TypeDef {
		defer func() { next++ }()
		if fixed {
			return b.EnumAt(next, name, values, sigils)
		}
		return b.Enum(name, values...)
	}
	config := typ(KindStruct, "Config")
	nodeConfig := typ(KindStruct, "NodeConfig")
	link := typ(KindUnion, "Link")
	dial := typ(KindStruct, "Dial")
	snapshot := typ(KindStruct, "Snapshot")
	commitRequest := typ(KindStruct, "CommitRequest")
	validateRequest := typ(KindStruct, "ValidateRequest")
	problem := typ(KindStruct, "Problem")
	problems := typ(KindAlias, "Problems")
	secret := typ(KindStruct, "Secret")
	names := typ(KindAlias, "Names")
	event := typ(KindUnion, "Event")
	revisionEvent := typ(KindStruct, "RevisionEvent")
	revisionState := enum("RevisionState", []uint64{64, 65, 66}, "pending", "confirmed", Camel("rolled_back"))
	nodeEvent := typ(KindStruct, "NodeEvent")
	nodeState := enum("NodeState", []uint64{67, 68, 69, 70}, "connected", "offline", "disabled", "removed")

	ref := func(td *TypeDef) TypeRef { return Named(td.ID) }
	str, u64, byts, boolean := Named(TypeString), Named(TypeUint), Named(TypeBytes), Named(TypeBool)
	field := func(td *TypeDef, name string, r TypeRef, optional bool) {
		var flags uint64
		if optional {
			flags = FieldOptional
		}
		td.AddField(Camel(name), r, flags)
	}
	field(config, "nodes", MapOf(str, ref(nodeConfig)), false)
	field(config, "defaults", MapOf(byts, str), true)
	field(config, "extensions", MapOf(str, byts), true)
	field(nodeConfig, "link", ref(link), false)
	field(nodeConfig, "peer", boolean, true)
	field(nodeConfig, "enabled", boolean, true)
	field(nodeConfig, "extensions", MapOf(str, byts), true)
	field(link, "dial", ref(dial), false)
	field(link, "credential", str, false)
	field(dial, "url", str, false)
	field(dial, "pin", byts, false)
	field(dial, "credential", str, false)
	field(snapshot, "revision", u64, false)
	field(snapshot, "config", ref(config), false)
	field(snapshot, "state", ref(revisionState), false)
	field(snapshot, "confirm_in_ms", u64, true)
	field(commitRequest, "base", u64, false)
	field(commitRequest, "config", ref(config), false)
	field(commitRequest, "confirm_within_ms", u64, false)
	field(validateRequest, "base", u64, false)
	field(validateRequest, "config", ref(config), false)
	field(problem, "path", ListOf(str), false)
	field(problem, "message", str, false)
	problems.Target = ListOf(ref(problem))
	field(secret, "name", str, false)
	field(secret, "value", byts, false)
	names.Target = ListOf(str)
	field(event, "snapshot", ref(snapshot), false)
	field(event, "revision", ref(revisionEvent), false)
	field(event, "node", ref(nodeEvent), false)
	field(revisionEvent, "revision", u64, false)
	field(revisionEvent, "state", ref(revisionState), false)
	field(revisionEvent, "confirm_in_ms", u64, true)
	field(nodeEvent, "node", str, false)
	field(nodeEvent, "revision", u64, false)
	field(nodeEvent, "state", ref(nodeState), false)
	field(nodeEvent, "message", str, true)

	unit := Named(TypeUnit)
	methods := []struct {
		name    string
		in, out TypeRef
		flags   uint64
	}{
		{"get", unit, ref(snapshot), MethodIdempotent},
		{"validate", ref(validateRequest), ref(problems), MethodIdempotent},
		{"commit", ref(commitRequest), u64, 0},
		{"confirm", u64, unit, MethodIdempotent},
		{"rollback", u64, u64, 0},
		{"set_secret", ref(secret), unit, 0},
		{"delete_secret", str, unit, MethodIdempotent},
		{"list_secrets", unit, ref(names), MethodIdempotent},
		{"watch", unit, StreamOf(ref(event)), 0},
	}
	for i, m := range methods {
		if fixed {
			svc.MethodAt(uint64(i), Camel(m.name), m.in, m.out, m.flags)
		} else {
			svc.Method(Camel(m.name), m.in, m.out, m.flags)
		}
	}
	return b
}

func adminVector(t *testing.T, name string) vector {
	t.Helper()
	for _, v := range loadVectors(t, "admin.json") {
		if v.str("name") == name {
			return v
		}
	}
	t.Fatalf("no vector %s", name)
	return nil
}

func TestBuilderHubAdminInterface(t *testing.T) {
	want := adminVector(t, "admin/interface")
	for _, fixed := range []bool{false, true} {
		i, err := hubAdmin(t, fixed).BuildInterface()
		if err != nil {
			t.Fatalf("fixed=%v: %v", fixed, err)
		}
		got, _ := i.CanonicalBytes()
		sameBytes(t, "canonical interface", got, want.hex(t, "canonical_cbor"))
		h, _ := i.Hash()
		sameBytes(t, "sparrow.hub.admin v1 interface hash", h, want.hex(t, "hash"))
	}
}

func TestBuilderHubAdminFacet(t *testing.T) {
	iface, err := hubAdmin(t, true).BuildInterface()
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder("sparrow.hub.admin", "1.0.0")
	b.SetID(20)
	if err := b.Implement(iface); err != nil {
		t.Fatal(err)
	}
	for _, m := range b.LookupService("Admin").Methods() {
		m.Annotations["sparrow.level"] = "manage"
	}
	f, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	want := adminVector(t, "admin/facet")
	got, _ := f.CanonicalBytes()
	sameBytes(t, "canonical facet", got, want.hex(t, "canonical_cbor"))
	h, _ := f.Hash()
	sameBytes(t, "facet hash", h, want.hex(t, "facet_hash"))
}

func TestBuilderAssignsInOrderWritten(t *testing.T) {
	b := NewBuilder("acme.notes", "1.0.0")
	svc := b.Service("Notes")
	note := b.Struct("Note", false)
	b.Remove(SpaceType) // a removed type keeps its slot
	color := b.Enum("Color", "red", "green")
	notFound := b.ErrorCode("NoteNotFound")
	files := b.Struct("Files", true)
	files.AddField("data", ByteStream(), 0)
	note.AddField("id", Named(TypeString), 0)
	note.AddField("pinned", Named(TypeBool), FieldOptional|FieldRemoved)
	note.AddField("color", Named(color.ID), FieldOptional|FieldDeprecated)
	get := svc.Method("getNote", Named(TypeString), Named(note.ID), MethodIdempotent)
	get.Errors = []uint64{5, notFound.ID}
	svc.RemoveMethod()
	upload := svc.Method("upload", Named(files.ID), Named(TypeUnit), 0)
	watch := svc.Method("watch", Named(TypeUnit), StreamOf(Named(note.ID)), MethodShared)
	other := b.Service("Other")
	fixed := other.MethodAt(10, "fixed", Named(TypeUnit), Named(TypeUnit), 0)
	after := other.Notification("after", Named(TypeString), 0)

	f, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		what      string
		got, want uint64
	}{
		{"service Notes", svc.ID(), 0},
		{"service Other", other.ID(), 1},
		{"type Note", note.ID, 64},
		{"type Color, after the removed slot", color.ID, 66},
		{"type Files", files.ID, 67},
		{"sigil Color.red", color.Values[0], 64},
		{"sigil Color.green", color.Values[1], 65},
		{"sigil NoteNotFound", notFound.ID, 66},
		{"method getNote", get.ID, 0},
		{"method upload, after the removed slot", upload.ID, 2},
		{"method watch", watch.ID, 3},
		{"method fixed", fixed.ID, 10},
		{"method after, after the fixed id", after.ID, 11},
		{"tag of color", note.Fields[2].Tag, 2},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: id %d, want %d", c.what, c.got, c.want)
		}
	}
	if want := []Retired{{SpaceType, 65}, {SpaceMethod, 1}}; len(f.Retired) != 2 || f.Retired[0] != want[0] || f.Retired[1] != want[1] {
		t.Errorf("retired %v, want %v", f.Retired, want)
	}
	flags := map[string]uint64{}
	for _, s := range f.Services {
		for _, m := range s.Methods {
			flags[m.Name] = m.Flags
		}
	}
	for name, want := range map[string]uint64{
		"getNote": MethodIdempotent,
		"upload":  MethodInputEnd, // Files reaches [4]
		"watch":   MethodShared | MethodOutputEnd,
		"after":   MethodNotification,
	} {
		if flags[name] != want {
			t.Errorf("%s: flags %#x, want %#x", name, flags[name], want)
		}
	}
}

func TestBuilderRejectsTakenIDs(t *testing.T) {
	b := NewBuilder("acme.x", "1.0.0")
	b.TypeAt(64, KindStruct, "A")
	b.TypeAt(64, KindStruct, "B")
	b.TypeAt(3, KindStruct, "C")
	if _, err := b.Build(); err == nil {
		t.Fatal("Build: want an error for a type id taken twice and a reserved one")
	}
}

func TestBuilderImplementKeepsShapes(t *testing.T) {
	iface, err := hubAdmin(t, true).BuildInterface()
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder("sparrow.hub.admin", "1.0.0")
	if err := b.Implement(iface); err != nil {
		t.Fatal(err)
	}
	// The facet's own definitions come after the interface's.
	extra := b.Struct("Extra", false)
	if extra.ID != 80 {
		t.Errorf("first own type: id %d, want 80", extra.ID)
	}
	m := b.LookupService("Admin").Method("ping", Named(TypeUnit), Named(TypeUnit), 0)
	if m.ID != 9 {
		t.Errorf("first own method: id %d, want 9", m.ID)
	}
	f, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	h, _ := iface.Hash()
	if !bytes.Equal(f.Implements, h) {
		t.Error("implements doesn't name the interface hash")
	}
	// Changing a shape the interface fixes is reported.
	b.LookupService("Admin").Methods()[0].Output = Named(TypeString)
	if _, err := b.Build(); err == nil {
		t.Error("Build: want a conformance error")
	}
}

func TestCamel(t *testing.T) {
	for in, want := range map[string]string{
		"set_secret": "setSecret", "confirm_within_ms": "confirmWithinMs", "rolled_back": "rolledBack", "get": "get",
	} {
		if got := Camel(in); got != want {
			t.Errorf("Camel(%q) = %q, want %q", in, got, want)
		}
	}
}
