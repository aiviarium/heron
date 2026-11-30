// Package sparrowschema is heron's model of a Sparrow protocol v2 schema
// (core section 6): facets, interfaces, schemas with facet references
// (schema format 2) and deltas; their canonical encoding and the facet,
// interface and schema hashes (6.6); validation; interface conformance on
// wire shapes (6.5); the compatibility check between versions of a facet
// (6.7); and a Builder that assigns ids in the order definitions are
// written, as Sparrow's FacetBuilder does.
//
// It follows the Sparrow commit pinned in testdata/sparrow.pin, whose test vectors
// the tests check byte for byte. It doesn't depend on Sparrow's Go module.
package sparrowschema

// Format is the schema document format this package implements.
const Format = 2

// Built-in TypeIds (core 6.3).
const (
	TypeUnit      uint64 = 0
	TypeBool      uint64 = 1
	TypeInt       uint64 = 2
	TypeUint      uint64 = 3
	TypeFloat32   uint64 = 4
	TypeFloat64   uint64 = 5
	TypeString    uint64 = 6
	TypeBytes     uint64 = 7
	TypeTimestamp uint64 = 8
	TypeUUID      uint64 = 9
	TypeDynamic   uint64 = 10
	TypeSymbol    uint64 = 11
)

// Reserved and free id ranges (core 6.1, 6.4).
const (
	// MaxBuiltinType is the highest built-in TypeId of protocol v2.
	MaxBuiltinType = TypeSymbol
	// FirstReservedBuiltinType to LastReservedBuiltinType are kept for
	// built-ins of later core versions; a schema that uses one is invalid.
	FirstReservedBuiltinType uint64 = 12
	LastReservedBuiltinType  uint64 = 31
	// FirstFreeType is the first TypeId a facet may define.
	FirstFreeType uint64 = 64
	// FirstFreeSigil is the first sigil a facet may define; 0-31 are the
	// core status codes and 32-47 the core metadata keys.
	FirstFreeSigil uint64 = 64
	// FirstFreeFacet is the first facet id outside the reserved range.
	FirstFreeFacet uint64 = 16
	// WebFacetID is the id of facet 1, sparrow.web.
	WebFacetID uint64 = 1
)

// Timestamp and UUID tags (core 3.5).
const (
	TagTimestamp uint64 = 1
	TagUUID      uint64 = 37
)

// TypeKind is the kind of a type definition.
type TypeKind uint64

// Type definition kinds.
const (
	KindStruct TypeKind = 0
	KindEnum   TypeKind = 1
	KindUnion  TypeKind = 2
	KindAlias  TypeKind = 3
)

func (k TypeKind) String() string {
	switch k {
	case KindStruct:
		return "struct"
	case KindEnum:
		return "enum"
	case KindUnion:
		return "union"
	case KindAlias:
		return "alias"
	}
	return "unknown"
}

// StructSparse is the struct flag of a struct encoded as a map.
const StructSparse uint64 = 0x1

// Field and variant flags.
const (
	FieldOptional   uint64 = 0x1
	FieldDeprecated uint64 = 0x2 // a hint, cleared in wire shapes
	FieldRemoved    uint64 = 0x4 // a tombstone
)

// Method flags (core 6.4).
const (
	MethodIdempotent   uint64 = 0x1 // a hint
	MethodNotification uint64 = 0x2
	MethodShared       uint64 = 0x4 // a hint
	MethodInputEnd     uint64 = 0x8
	MethodOutputEnd    uint64 = 0x10

	// MethodHintFlags are cleared in wire shapes and may change freely.
	MethodHintFlags = MethodIdempotent | MethodShared
	// MethodFixedFlags never change once a method is defined.
	MethodFixedFlags = MethodNotification | MethodInputEnd | MethodOutputEnd
)

// SigilKind is the kind of a sigil.
type SigilKind uint64

// Sigil kinds.
const (
	SigilEnumValue SigilKind = 0
	SigilError     SigilKind = 1
	SigilSymbol    SigilKind = 2
)

// Space names an id space in `retired` and in conformance mismatches.
type Space uint64

// Id spaces.
const (
	SpaceType    Space = 0
	SpaceService Space = 1
	SpaceMethod  Space = 2
	SpaceSigil   Space = 3
)

func (s Space) String() string {
	switch s {
	case SpaceType:
		return "type"
	case SpaceService:
		return "service"
	case SpaceMethod:
		return "method"
	case SpaceSigil:
		return "sigil"
	}
	return "space?"
}

// Annotations are profile-defined metadata, {* tstr => any}. Values are
// CBOR values as cbor.go describes them. Nil encodes as {}.
type Annotations map[string]any

// RefKind is the form of a type reference.
type RefKind uint8

// Type reference forms (core 6.3).
const (
	RefNamed      RefKind = iota // uint: a TypeId
	RefList                      // [0, T]
	RefMap                       // [1, K, V]
	RefOptional                  // [2, T]
	RefStream                    // [3, T]: a method's whole input or output only
	RefByteStream                // [4]
)

// TypeRef is a type reference.
type TypeRef struct {
	Kind RefKind
	ID   uint64   // RefNamed
	Elem *TypeRef // list, optional and stream element; map value
	Key  *TypeRef // map key
}

// Named returns a reference to a TypeId.
func Named(id uint64) TypeRef { return TypeRef{Kind: RefNamed, ID: id} }

// ListOf returns [0, t].
func ListOf(t TypeRef) TypeRef { return TypeRef{Kind: RefList, Elem: &t} }

// MapOf returns [1, k, v].
func MapOf(k, v TypeRef) TypeRef { return TypeRef{Kind: RefMap, Key: &k, Elem: &v} }

// OptionalOf returns [2, t].
func OptionalOf(t TypeRef) TypeRef { return TypeRef{Kind: RefOptional, Elem: &t} }

// StreamOf returns [3, t].
func StreamOf(t TypeRef) TypeRef { return TypeRef{Kind: RefStream, Elem: &t} }

// ByteStream returns [4].
func ByteStream() TypeRef { return TypeRef{Kind: RefByteStream} }

// Equal reports whether two references are the same.
func (r TypeRef) Equal(o TypeRef) bool {
	if r.Kind != o.Kind || r.ID != o.ID || (r.Elem == nil) != (o.Elem == nil) || (r.Key == nil) != (o.Key == nil) {
		return false
	}
	if r.Elem != nil && !r.Elem.Equal(*o.Elem) {
		return false
	}
	return r.Key == nil || r.Key.Equal(*o.Key)
}

// Field is a struct field or a union variant:
// [tag, name, type, flags, annotations].
type Field struct {
	Tag         uint64
	Name        string
	Type        TypeRef
	Flags       uint64
	Annotations Annotations
}

// Removed reports whether the field is a tombstone (flag 0x4).
func (f *Field) Removed() bool { return f.Flags&FieldRemoved != 0 }

// Optional reports flag 0x1.
func (f *Field) Optional() bool { return f.Flags&FieldOptional != 0 }

// TypeDef is a type definition:
//
//	[0, id, name, fields, flags, annotations]  struct
//	[1, id, name, values, annotations]         enum
//	[2, id, name, variants, annotations]       union
//	[3, id, name, target, annotations]         alias
type TypeDef struct {
	Kind        TypeKind
	ID          uint64
	Name        string
	Fields      []Field  // struct fields or union variants
	Flags       uint64   // struct flags
	Values      []uint64 // enum values: kind-0 sigil ids
	Target      TypeRef  // alias target
	Annotations Annotations
}

// Method is [id, name, input, output, errors, flags, annotations].
type Method struct {
	ID          uint64
	Name        string
	Input       TypeRef
	Output      TypeRef
	Errors      []uint64 // error sigils beyond the core codes
	Flags       uint64
	Annotations Annotations
}

// Service is [id, name, methods, annotations].
type Service struct {
	ID          uint64
	Name        string
	Methods     []Method
	Annotations Annotations
}

// Sigil is [id, name, kind, annotations].
type Sigil struct {
	ID          uint64
	Name        string
	Kind        SigilKind
	Annotations Annotations
}

// Retired is an entry of a facet's retired list: [space, id].
type Retired struct {
	Space Space
	ID    uint64
}

// Facet is a self-contained part of a schema:
// [id, name, version, types, services, sigils, implements, retired, annotations].
type Facet struct {
	ID          uint64
	Name        string
	Version     string
	Types       []TypeDef
	Services    []Service
	Sigils      []Sigil
	Implements  []byte // an interface hash; nil is null
	Retired     []Retired
	Annotations Annotations
}

// Interface is a contract several facets implement:
// [name, version, types, services, sigils].
type Interface struct {
	Name     string
	Version  string
	Types    []TypeDef
	Services []Service
	Sigils   []Sigil
}

// Schema is a peer's schema document:
// [format, name, version, facets, annotations].
type Schema struct {
	Format      uint64
	Name        string
	Version     string
	Facets      []Facet
	Annotations Annotations
}

// DeltaOpKind selects a delta operation.
type DeltaOpKind uint64

// Delta operations (core 6.6).
const (
	OpPut         DeltaOpKind = 0 // [0, facet / facet-ref]
	OpRemove      DeltaOpKind = 1 // [1, facet_id]
	OpAnnotations DeltaOpKind = 2 // [2, annotations]
	OpVersion     DeltaOpKind = 3 // [3, version]
)

// DeltaOp is one delta operation.
type DeltaOp struct {
	Op          DeltaOpKind
	Facet       *Facet      // OpPut
	FacetID     uint64      // OpRemove
	Annotations Annotations // OpAnnotations
	Version     string      // OpVersion
}

// Delta is a list of operations applied in order.
type Delta []DeltaOp

// Type returns the type with an id, or nil.
func (f *Facet) Type(id uint64) *TypeDef { return findType(f.Types, id) }

// Sigil returns the sigil with an id, or nil.
func (f *Facet) Sigil(id uint64) *Sigil { return findSigil(f.Sigils, id) }

// Service returns the service with an id, or nil.
func (f *Facet) Service(id uint64) *Service { return findService(f.Services, id) }

// Method returns the method with an id and the service holding it.
func (f *Facet) Method(id uint64) (*Method, *Service) { return findMethod(f.Services, id) }

// Type returns the type with an id, or nil.
func (i *Interface) Type(id uint64) *TypeDef { return findType(i.Types, id) }

// Sigil returns the sigil with an id, or nil.
func (i *Interface) Sigil(id uint64) *Sigil { return findSigil(i.Sigils, id) }

// Facet returns the facet with an id, or nil.
func (s *Schema) Facet(id uint64) *Facet {
	for i := range s.Facets {
		if s.Facets[i].ID == id {
			return &s.Facets[i]
		}
	}
	return nil
}

func findType(ts []TypeDef, id uint64) *TypeDef {
	for i := range ts {
		if ts[i].ID == id {
			return &ts[i]
		}
	}
	return nil
}

func findSigil(ss []Sigil, id uint64) *Sigil {
	for i := range ss {
		if ss[i].ID == id {
			return &ss[i]
		}
	}
	return nil
}

func findService(ss []Service, id uint64) *Service {
	for i := range ss {
		if ss[i].ID == id {
			return &ss[i]
		}
	}
	return nil
}

func findMethod(ss []Service, id uint64) (*Method, *Service) {
	for i := range ss {
		for j := range ss[i].Methods {
			if ss[i].Methods[j].ID == id {
				return &ss[i].Methods[j], &ss[i]
			}
		}
	}
	return nil, nil
}
