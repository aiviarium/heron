package sparrowschema

import (
	"fmt"
)

// Error is a schema error. Code is a stable identifier, the vocabulary of
// Sparrow's test vectors; Detail is for people.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string { return "sparrow schema: " + string(e.Code) + ": " + e.Detail }

// Code identifies the kind of a schema error.
type Code string

// Error codes, as Sparrow's test vectors name them.
const (
	CodeMalformed             Code = "malformed"
	CodeUnsupportedFormat     Code = "unsupported_format"
	CodeBadTypeRef            Code = "bad_type_ref"
	CodeUnknownDeltaOp        Code = "unknown_delta_op"
	CodeInvalidName           Code = "invalid_name"
	CodeReservedID            Code = "reserved_id"
	CodeDuplicateID           Code = "duplicate_id"
	CodeRetiredIDReused       Code = "retired_id_reused"
	CodeBadRetiredEntry       Code = "bad_retired_entry"
	CodeDanglingReference     Code = "dangling_reference"
	CodeStreamMisplaced       Code = "stream_type_misplaced"
	CodeMissingEndFlag        Code = "missing_end_flag"
	CodeFloat                 Code = "float_in_canonical_data"
	CodeBadSigilKind          Code = "bad_sigil_kind"
	CodeInterfaceNotClosed    Code = "interface_not_closed"
	CodeFacetsNotSorted       Code = "facets_not_sorted"
	CodeDuplicateFacetID      Code = "duplicate_facet_id"
	CodeDuplicateFacetName    Code = "duplicate_facet_name"
	CodeReservedFacetID       Code = "reserved_facet_id"
	CodeFacet1Mismatch        Code = "facet1_mismatch"
	CodeFacetRenamed          Code = "facet_renamed"
	CodeMajorVersionChanged   Code = "major_version_changed"
	CodeRetiredNotCarriedOver Code = "retired_not_carried_over"
	CodeDroppedIDNotRetired   Code = "dropped_id_not_retired"
	CodeIncompatibleChange    Code = "incompatible_change"
	CodeRemovedFacetMismatch  Code = "removed_facet_mismatch"
	CodeUnknownFacet          Code = "unknown_facet"
	CodeHashMismatch          Code = "hash_mismatch"
	CodeEpochMismatch         Code = "epoch_mismatch"
	CodeImplementsMismatch    Code = "implements_mismatch"
	CodeReservedTypeID        Code = "reserved_type_id"
	CodeInvalidNotification   Code = "invalid_notification"
	CodeDuplicateSigilName    Code = "duplicate_sigil_name"
	CodeSigilInTwoEnums       Code = "sigil_in_two_enums"
)

func errorf(code Code, f string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(f, args...)}
}

// DecodeFacet decodes a facet document.
func DecodeFacet(b []byte) (*Facet, error) {
	v, err := Decode(b)
	if err != nil {
		return nil, errorf(CodeMalformed, "%v", err)
	}
	return FacetFromValue(v)
}

// DecodeInterface decodes an interface document.
func DecodeInterface(b []byte) (*Interface, error) {
	v, err := Decode(b)
	if err != nil {
		return nil, errorf(CodeMalformed, "%v", err)
	}
	return InterfaceFromValue(v)
}

// DecodeSchema decodes a schema document, resolving its facet references.
func DecodeSchema(b []byte) (*Schema, error) {
	v, err := Decode(b)
	if err != nil {
		return nil, errorf(CodeMalformed, "%v", err)
	}
	return SchemaFromValue(v)
}

// DecodeDelta decodes a delta to be applied to base (nil: an empty
// schema), resolving its facet references against the schema as it stands
// at each operation.
func DecodeDelta(base *Schema, b []byte) (Delta, error) {
	v, err := Decode(b)
	if err != nil {
		return nil, errorf(CodeMalformed, "%v", err)
	}
	return DeltaFromValue(base, v)
}

// FacetFromValue reads a facet from its decoded CBOR value.
func FacetFromValue(v any) (*Facet, error) {
	r := &reader{}
	f := r.facet(r.array(v, "facet", 9))
	return f, r.err
}

// InterfaceFromValue reads an interface from its decoded CBOR value.
func InterfaceFromValue(v any) (*Interface, error) {
	r := &reader{}
	a := r.array(v, "interface", 5)
	if r.err != nil {
		return nil, r.err
	}
	i := &Interface{Name: r.text(a[0], "interface name"), Version: r.text(a[1], "interface version")}
	i.Types, i.Services, i.Sigils = r.types(a[2]), r.services(a[3]), r.sigils(a[4])
	return i, r.err
}

// SchemaFromValue reads a schema document from its decoded CBOR value,
// resolving each facet reference to a facet listed before it.
func SchemaFromValue(v any) (*Schema, error) {
	r := &reader{}
	a := r.array(v, "schema", 5)
	if r.err != nil {
		return nil, r.err
	}
	s := &Schema{Format: r.uint(a[0], "schema format"), Name: r.text(a[1], "schema name"), Version: r.text(a[2], "schema version")}
	if r.err == nil && s.Format != Format {
		return nil, errorf(CodeUnsupportedFormat, "schema format %d, want %d", s.Format, Format)
	}
	listed := map[uint64]int{}
	for _, fv := range r.array(a[3], "facets", -1) {
		f, same, ref := r.facetOrRef(fv)
		if r.err != nil {
			return nil, r.err
		}
		if ref {
			j, ok := listed[same]
			if !ok {
				return nil, errorf(CodeUnknownFacet, "facet %d refers to facet %d, which isn't listed before it", f.ID, same)
			}
			f = s.Facets[j].renamed(f.ID, f.Name)
		}
		listed[f.ID] = len(s.Facets)
		s.Facets = append(s.Facets, *f)
	}
	s.Annotations = r.annotations(a[4], "schema annotations")
	return s, r.err
}

// DeltaFromValue reads a delta to be applied to base from its decoded
// CBOR value.
func DeltaFromValue(base *Schema, v any) (Delta, error) {
	r := &reader{}
	cur := map[uint64]*Facet{}
	if base != nil {
		for i := range base.Facets {
			cur[base.Facets[i].ID] = &base.Facets[i]
		}
	}
	var out Delta
	for _, ov := range r.array(v, "delta", -1) {
		a := r.array(ov, "delta op", 2)
		if r.err != nil {
			return nil, r.err
		}
		op := DeltaOp{Op: DeltaOpKind(r.uint(a[0], "delta op kind"))}
		switch op.Op {
		case OpPut:
			f, same, ref := r.facetOrRef(a[1])
			if r.err != nil {
				return nil, r.err
			}
			if ref {
				src := cur[same]
				if src == nil {
					return nil, errorf(CodeUnknownFacet, "facet %d refers to facet %d, which isn't in the schema", f.ID, same)
				}
				f = src.renamed(f.ID, f.Name)
			}
			op.Facet = f
			cur[f.ID] = f
		case OpRemove:
			op.FacetID = r.uint(a[1], "removed facet id")
			delete(cur, op.FacetID)
		case OpAnnotations:
			op.Annotations = r.annotations(a[1], "delta annotations")
		case OpVersion:
			op.Version = r.text(a[1], "delta version")
		default:
			return nil, errorf(CodeUnknownDeltaOp, "delta op %d", op.Op)
		}
		out = append(out, op)
	}
	return out, r.err
}

func (f *Facet) renamed(id uint64, name string) *Facet {
	c := f.Clone()
	c.ID, c.Name = id, name
	return c
}

// TypeRefFromValue reads a type reference from its decoded CBOR value.
func TypeRefFromValue(v any) (TypeRef, error) {
	r := &reader{}
	t := r.typeRef(v)
	return t, r.err
}

// reader reads schema structures from decoded CBOR values; the first
// error sticks.
type reader struct{ err error }

func (r *reader) bad(what string, v any) {
	if r.err == nil {
		r.err = errorf(CodeMalformed, "%s: unexpected %T", what, v)
	}
}

// array reads an array of n elements, or any length for n < 0, or for a
// list of lengths in alt.
func (r *reader) array(v any, what string, n int, alt ...int) []any {
	a, ok := v.([]any)
	if !ok {
		r.bad(what, v)
		return make([]any, max(n, 0))
	}
	if n < 0 || len(a) == n {
		return a
	}
	for _, m := range alt {
		if len(a) == m {
			return a
		}
	}
	if r.err == nil {
		r.err = errorf(CodeMalformed, "%s: %d elements, want %d", what, len(a), n)
	}
	return make([]any, max(n, 0))
}

func (r *reader) uint(v any, what string) uint64 {
	if x, ok := v.(uint64); ok {
		return x
	}
	r.bad(what, v)
	return 0
}

func (r *reader) text(v any, what string) string {
	if x, ok := v.(string); ok {
		return x
	}
	r.bad(what, v)
	return ""
}

func (r *reader) uints(v any, what string) []uint64 {
	a := r.array(v, what, -1)
	out := make([]uint64, 0, len(a))
	for _, x := range a {
		out = append(out, r.uint(x, what))
	}
	return out
}

func (r *reader) annotations(v any, what string) Annotations {
	switch m := v.(type) {
	case map[string]any:
		a := make(Annotations, len(m))
		for k, x := range m {
			a[k] = x
		}
		return a
	case Map:
		if len(m) == 0 {
			return Annotations{}
		}
	}
	r.bad(what, v)
	return nil
}

func (r *reader) facetOrRef(v any) (*Facet, uint64, bool) {
	a := r.array(v, "facet", 9, 3)
	if r.err != nil {
		return &Facet{}, 0, false
	}
	if len(a) == 3 {
		f := &Facet{ID: r.uint(a[0], "facet id"), Name: r.text(a[1], "facet name")}
		return f, r.uint(a[2], "same_as"), true
	}
	return r.facet(a), 0, false
}

func (r *reader) facet(a []any) *Facet {
	if r.err != nil {
		return &Facet{}
	}
	f := &Facet{ID: r.uint(a[0], "facet id"), Name: r.text(a[1], "facet name"), Version: r.text(a[2], "facet version")}
	f.Types, f.Services, f.Sigils = r.types(a[3]), r.services(a[4]), r.sigils(a[5])
	switch x := a[6].(type) {
	case nil:
	case []byte:
		f.Implements = append([]byte{}, x...)
	default:
		r.bad("implements", x)
	}
	f.Retired = []Retired{}
	for _, e := range r.array(a[7], "retired", -1) {
		p := r.array(e, "retired entry", 2)
		f.Retired = append(f.Retired, Retired{Space(r.uint(p[0], "retired space")), r.uint(p[1], "retired id")})
	}
	f.Annotations = r.annotations(a[8], "facet annotations")
	return f
}

func (r *reader) types(v any) []TypeDef {
	out := []TypeDef{}
	for _, tv := range r.array(v, "types", -1) {
		a := r.array(tv, "type", 5, 6)
		if r.err != nil {
			return out
		}
		t := TypeDef{Kind: TypeKind(r.uint(a[0], "type kind")), ID: r.uint(a[1], "type id"), Name: r.text(a[2], "type name")}
		want := 5
		if t.Kind == KindStruct {
			want = 6
		}
		if len(a) != want {
			r.err = errorf(CodeMalformed, "type %d: %d elements, want %d", t.ID, len(a), want)
			return out
		}
		switch t.Kind {
		case KindStruct, KindUnion:
			t.Fields = r.fields(a[3])
			if t.Kind == KindStruct {
				t.Flags = r.uint(a[4], "struct flags")
			}
		case KindEnum:
			t.Values = r.uints(a[3], "enum values")
		case KindAlias:
			t.Target = r.typeRef(a[3])
		default:
			r.err = errorf(CodeMalformed, "type %d has unknown kind %d", t.ID, t.Kind)
			return out
		}
		t.Annotations = r.annotations(a[len(a)-1], "type annotations")
		out = append(out, t)
	}
	return out
}

func (r *reader) fields(v any) []Field {
	out := []Field{}
	for _, fv := range r.array(v, "fields", -1) {
		a := r.array(fv, "field", 5)
		out = append(out, Field{
			Tag: r.uint(a[0], "field tag"), Name: r.text(a[1], "field name"), Type: r.typeRef(a[2]),
			Flags: r.uint(a[3], "field flags"), Annotations: r.annotations(a[4], "field annotations"),
		})
	}
	return out
}

func (r *reader) typeRef(v any) TypeRef {
	if id, ok := v.(uint64); ok {
		return Named(id)
	}
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		r.err = errorf(CodeBadTypeRef, "type reference %v", v)
		return TypeRef{}
	}
	op, ok := a[0].(uint64)
	switch {
	case ok && op == 0 && len(a) == 2:
		return ListOf(r.typeRef(a[1]))
	case ok && op == 1 && len(a) == 3:
		return MapOf(r.typeRef(a[1]), r.typeRef(a[2]))
	case ok && op == 2 && len(a) == 2:
		return OptionalOf(r.typeRef(a[1]))
	case ok && op == 3 && len(a) == 2:
		return StreamOf(r.typeRef(a[1]))
	case ok && op == 4 && len(a) == 1:
		return ByteStream()
	}
	if r.err == nil {
		r.err = errorf(CodeBadTypeRef, "type reference %v", v)
	}
	return TypeRef{}
}

func (r *reader) services(v any) []Service {
	out := []Service{}
	for _, sv := range r.array(v, "services", -1) {
		a := r.array(sv, "service", 4)
		s := Service{ID: r.uint(a[0], "service id"), Name: r.text(a[1], "service name"), Methods: []Method{}}
		for _, mv := range r.array(a[2], "methods", -1) {
			m := r.array(mv, "method", 7)
			s.Methods = append(s.Methods, Method{
				ID: r.uint(m[0], "method id"), Name: r.text(m[1], "method name"),
				Input: r.typeRef(m[2]), Output: r.typeRef(m[3]), Errors: r.uints(m[4], "method errors"),
				Flags: r.uint(m[5], "method flags"), Annotations: r.annotations(m[6], "method annotations"),
			})
		}
		s.Annotations = r.annotations(a[3], "service annotations")
		out = append(out, s)
	}
	return out
}

func (r *reader) sigils(v any) []Sigil {
	out := []Sigil{}
	for _, sv := range r.array(v, "sigils", -1) {
		a := r.array(sv, "sigil", 4)
		out = append(out, Sigil{
			ID: r.uint(a[0], "sigil id"), Name: r.text(a[1], "sigil name"),
			Kind: SigilKind(r.uint(a[2], "sigil kind")), Annotations: r.annotations(a[3], "sigil annotations"),
		})
	}
	return out
}
