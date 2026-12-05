package sparrowschema

import (
	"errors"
	"fmt"
	"strings"
)

// Builder builds a facet or an interface from definitions in the order
// they're written, assigning ids as Sparrow's FacetBuilder does: types and
// sigils from 64, services and methods from 0, each space counting on its
// own, struct field and union variant tags from 0 within their type. An
// enum's value sigils are assigned as the enum is defined, before the next
// sigil. A fixed id (an interface's, or one taken with Implement) is used
// as written, and the space's counter goes on after it when it's ahead; a
// removed definition keeps its slot, so nothing after it moves, and its id
// goes into retired.
//
// A Builder collects errors, such as an id taken twice; Build and
// BuildInterface report them.
type Builder struct {
	id          uint64
	name        string
	version     string
	annotations Annotations
	types       []*TypeDef
	services    []*ServiceBuilder
	sigils      []*Sigil
	retired     []Retired
	implements  *Interface
	// implementsHash is the hash of implements.
	implementsHash []byte

	next map[Space]uint64
	used map[Space]map[uint64]bool
	errs []error
}

// NewBuilder starts a facet or interface with a name and version.
func NewBuilder(name, version string) *Builder {
	b := &Builder{
		name: name, version: version, annotations: Annotations{},
		next: map[Space]uint64{SpaceType: FirstFreeType, SpaceSigil: FirstFreeSigil, SpaceService: 0, SpaceMethod: 0},
		used: map[Space]map[uint64]bool{SpaceType: {}, SpaceSigil: {}, SpaceService: {}, SpaceMethod: {}},
	}
	return b
}

// SetID fixes the facet id. Left at 0, the node or hub assigns one.
func (b *Builder) SetID(id uint64) { b.id = id }

// Annotate sets a key of the facet's annotations.
func (b *Builder) Annotate(key string, v any) { b.annotations[key] = v }

func (b *Builder) errorf(f string, args ...any) { b.errs = append(b.errs, fmt.Errorf(f, args...)) }

// assign returns the next id of a space.
func (b *Builder) assign(space Space) uint64 {
	id := b.next[space]
	for b.used[space][id] {
		id++
	}
	b.used[space][id] = true
	b.next[space] = id + 1
	return id
}

// take uses a fixed id of a space.
func (b *Builder) take(space Space, id uint64) uint64 {
	switch {
	case b.used[space][id]:
		b.errorf("%v id %d is taken twice", space, id)
	case space == SpaceType && id < FirstFreeType:
		b.errorf("type id %d is reserved", id)
	case space == SpaceSigil && id < FirstFreeSigil:
		b.errorf("sigil id %d is reserved", id)
	}
	b.used[space][id] = true
	if id >= b.next[space] {
		b.next[space] = id + 1
	}
	return id
}

// Remove keeps the slot of a removed definition: it takes the next id of
// the space, or fixed ids when given, and lists them in retired.
func (b *Builder) Remove(space Space, fixed ...uint64) []uint64 {
	ids := fixed
	if len(ids) == 0 {
		ids = []uint64{b.assign(space)}
	} else {
		for _, id := range ids {
			b.take(space, id)
		}
	}
	for _, id := range ids {
		b.retired = append(b.retired, Retired{space, id})
	}
	return ids
}

// --- types ------------------------------------------------------------------

func (b *Builder) addType(t *TypeDef) *TypeDef {
	if t.Annotations == nil {
		t.Annotations = Annotations{}
	}
	b.types = append(b.types, t)
	return t
}

// Type defines a struct, union or alias with the next type id. Add fields
// or variants with AddField; set an alias's Target.
func (b *Builder) Type(kind TypeKind, name string) *TypeDef {
	return b.addType(&TypeDef{Kind: kind, ID: b.assign(SpaceType), Name: name, Fields: []Field{}})
}

// TypeAt defines a type with a fixed id.
func (b *Builder) TypeAt(id uint64, kind TypeKind, name string) *TypeDef {
	return b.addType(&TypeDef{Kind: kind, ID: b.take(SpaceType, id), Name: name, Fields: []Field{}})
}

// Struct defines a struct; sparse makes it a map from tag to value.
func (b *Builder) Struct(name string, sparse bool) *TypeDef {
	t := b.Type(KindStruct, name)
	if sparse {
		t.Flags = StructSparse
	}
	return t
}

// Union defines a union.
func (b *Builder) Union(name string) *TypeDef { return b.Type(KindUnion, name) }

// Alias defines a named alias of a type reference, which a dynamic value
// needs to name a composite.
func (b *Builder) Alias(name string, target TypeRef) *TypeDef {
	t := b.Type(KindAlias, name)
	t.Target = target
	return t
}

// Enum defines an enum: first a kind-0 sigil for each value, named
// "<enum>.<value>", then the enum's type id.
func (b *Builder) Enum(name string, values ...string) *TypeDef {
	sigils := make([]uint64, len(values))
	for i, v := range values {
		sigils[i] = b.addSigil(b.assign(SpaceSigil), name+"."+v, SigilEnumValue).ID
	}
	t := b.addType(&TypeDef{Kind: KindEnum, ID: b.assign(SpaceType), Name: name})
	t.Values = sigils
	return t
}

// EnumAt defines an enum with a fixed type id and fixed value sigils, one
// for each value.
func (b *Builder) EnumAt(id uint64, name string, values []string, sigils []uint64) *TypeDef {
	if len(values) != len(sigils) {
		b.errorf("enum %s: %d values but %d sigils", name, len(values), len(sigils))
	}
	ids := make([]uint64, 0, len(sigils))
	for i, s := range sigils {
		v := fmt.Sprint(i)
		if i < len(values) {
			v = values[i]
		}
		ids = append(ids, b.addSigil(b.take(SpaceSigil, s), name+"."+v, SigilEnumValue).ID)
	}
	t := b.addType(&TypeDef{Kind: KindEnum, ID: b.take(SpaceType, id), Name: name})
	t.Values = ids
	return t
}

// AddField adds a struct field or union variant with the tag after the
// last one's; flags may hold FieldOptional, FieldDeprecated and
// FieldRemoved (a tombstone, with its last type).
func (t *TypeDef) AddField(name string, ref TypeRef, flags uint64) *Field {
	tag := uint64(0)
	if n := len(t.Fields); n > 0 {
		tag = t.Fields[n-1].Tag + 1
	}
	return t.AddFieldAt(tag, name, ref, flags)
}

// AddFieldAt adds a struct field or union variant with a fixed tag. The
// field it returns is valid until the next field is added.
func (t *TypeDef) AddFieldAt(tag uint64, name string, ref TypeRef, flags uint64) *Field {
	t.Fields = append(t.Fields, Field{Tag: tag, Name: name, Type: ref, Flags: flags, Annotations: Annotations{}})
	return &t.Fields[len(t.Fields)-1]
}

// --- sigils -----------------------------------------------------------------

func (b *Builder) addSigil(id uint64, name string, kind SigilKind) *Sigil {
	s := &Sigil{ID: id, Name: name, Kind: kind, Annotations: Annotations{}}
	b.sigils = append(b.sigils, s)
	return s
}

// ErrorCode defines an error code of the facet's own, a kind-1 sigil.
func (b *Builder) ErrorCode(name string) *Sigil {
	return b.addSigil(b.assign(SpaceSigil), name, SigilError)
}

// Symbol defines an interned symbol, a kind-2 sigil.
func (b *Builder) Symbol(name string) *Sigil {
	return b.addSigil(b.assign(SpaceSigil), name, SigilSymbol)
}

// SigilAnnotations are the annotations of the sigil with the id, or a
// throwaway map when there's none.
func (b *Builder) SigilAnnotations(id uint64) Annotations {
	for _, s := range b.sigils {
		if s.ID == id {
			return s.Annotations
		}
	}
	return Annotations{}
}

// SigilAt defines a sigil with a fixed id.
func (b *Builder) SigilAt(id uint64, name string, kind SigilKind) *Sigil {
	return b.addSigil(b.take(SpaceSigil, id), name, kind)
}

// --- services and methods -----------------------------------------------------

// ServiceBuilder adds methods to a service. Method ids are unique within
// the facet, so they count across its services.
type ServiceBuilder struct {
	b       *Builder
	svc     Service
	methods []*Method
}

func (b *Builder) addService(id uint64, name string) *ServiceBuilder {
	s := &ServiceBuilder{b: b, svc: Service{ID: id, Name: name, Annotations: Annotations{}}}
	b.services = append(b.services, s)
	return s
}

// Service starts a service with the next service id.
func (b *Builder) Service(name string) *ServiceBuilder {
	return b.addService(b.assign(SpaceService), name)
}

// ServiceAt starts a service with a fixed id.
func (b *Builder) ServiceAt(id uint64, name string) *ServiceBuilder {
	return b.addService(b.take(SpaceService, id), name)
}

// ID returns the service id.
func (s *ServiceBuilder) ID() uint64 { return s.svc.ID }

// Annotate sets a key of the service's annotations.
func (s *ServiceBuilder) Annotate(key string, v any) { s.svc.Annotations[key] = v }

// Annotations are the service's annotations.
func (s *ServiceBuilder) Annotations() Annotations { return s.svc.Annotations }

func (s *ServiceBuilder) add(id uint64, name string, in, out TypeRef, flags uint64) *Method {
	m := &Method{ID: id, Name: name, Input: in, Output: out, Errors: []uint64{}, Flags: flags, Annotations: Annotations{}}
	s.methods = append(s.methods, m)
	return m
}

// Method adds a method with the next method id. Flags are the ones the
// author decides (0x1, 0x2, 0x4); Build adds 0x8 and 0x10 where a half is
// a stream or reaches [4].
func (s *ServiceBuilder) Method(name string, in, out TypeRef, flags uint64) *Method {
	return s.add(s.b.assign(SpaceMethod), name, in, out, flags)
}

// MethodAt adds a method with a fixed id.
func (s *ServiceBuilder) MethodAt(id uint64, name string, in, out TypeRef, flags uint64) *Method {
	return s.add(s.b.take(SpaceMethod, id), name, in, out, flags)
}

// Notification adds a notification: flag 0x2 and output unit.
func (s *ServiceBuilder) Notification(name string, in TypeRef, flags uint64) *Method {
	return s.Method(name, in, Named(TypeUnit), flags|MethodNotification)
}

// RemoveMethod keeps the slot of a removed method and retires its id.
func (s *ServiceBuilder) RemoveMethod(fixed ...uint64) []uint64 {
	return s.b.Remove(SpaceMethod, fixed...)
}

// --- implementing an interface ------------------------------------------------

// Implement takes every definition of an interface with its fixed ids and
// names the interface's hash in `implements`. Definitions of the facet's
// own written after it get ids after the interface's. Build checks that
// the facet still conforms.
func (b *Builder) Implement(iface *Interface) error {
	h, err := iface.Hash()
	if err != nil {
		return err
	}
	c := iface.Canonical()
	b.implements = iface
	for i := range c.Types {
		t := c.Types[i]
		b.take(SpaceType, t.ID)
		b.addType(&t)
	}
	for i := range c.Sigils {
		s := c.Sigils[i]
		b.take(SpaceSigil, s.ID)
		if s.Annotations == nil {
			s.Annotations = Annotations{}
		}
		b.sigils = append(b.sigils, &s)
	}
	for i := range c.Services {
		svc := c.Services[i]
		sb := b.addService(b.take(SpaceService, svc.ID), svc.Name)
		if svc.Annotations != nil {
			sb.svc.Annotations = svc.Annotations
		}
		for j := range svc.Methods {
			m := svc.Methods[j]
			b.take(SpaceMethod, m.ID)
			if m.Annotations == nil {
				m.Annotations = Annotations{}
			}
			sb.methods = append(sb.methods, &m)
		}
	}
	b.implementsHash = h
	return nil
}

// LookupService returns the service with a name, as Implement added it.
func (b *Builder) LookupService(name string) *ServiceBuilder {
	for _, s := range b.services {
		if s.svc.Name == name {
			return s
		}
	}
	return nil
}

// Methods returns the service's methods, for setting annotations on the
// ones Implement added.
func (s *ServiceBuilder) Methods() []*Method { return s.methods }

// --- building -----------------------------------------------------------------

func (b *Builder) defs() ([]TypeDef, []Service, []Sigil) {
	types := make([]TypeDef, 0, len(b.types))
	byID := map[uint64]*TypeDef{}
	for _, t := range b.types {
		types = append(types, t.clone())
	}
	for i := range types {
		byID[types[i].ID] = &types[i]
	}
	services := make([]Service, 0, len(b.services))
	for _, sb := range b.services {
		s := sb.svc.clone()
		s.Methods = make([]Method, 0, len(sb.methods))
		for _, m := range sb.methods {
			c := m.clone()
			if NeedsEnd(c.Input, byID) {
				c.Flags |= MethodInputEnd
			}
			if NeedsEnd(c.Output, byID) {
				c.Flags |= MethodOutputEnd
			}
			s.Methods = append(s.Methods, c)
		}
		services = append(services, s)
	}
	sigils := make([]Sigil, 0, len(b.sigils))
	for _, s := range b.sigils {
		c := *s
		c.Annotations = s.Annotations.clone()
		sigils = append(sigils, c)
	}
	return types, services, sigils
}

// Build returns the facet in canonical form, valid, and conforming to the
// interface it implements.
func (b *Builder) Build() (*Facet, error) {
	if len(b.errs) > 0 {
		return nil, errors.Join(b.errs...)
	}
	f := &Facet{ID: b.id, Name: b.name, Version: b.version, Retired: append([]Retired{}, b.retired...), Annotations: b.annotations.clone()}
	f.Types, f.Services, f.Sigils = b.defs()
	if b.implements != nil {
		f.Implements = append([]byte{}, b.implementsHash...)
	}
	f = f.Canonical()
	probe := f.Clone()
	if probe.ID == 0 {
		probe.ID = FirstFreeFacet
	}
	if err := probe.Validate(); err != nil {
		return nil, err
	}
	if b.implements != nil {
		if m := Conforms(f, b.implements); m != nil {
			return nil, m
		}
	}
	return f, nil
}

// BuildInterface returns the definitions as an interface in canonical
// form, valid and closed. An interface has no retired ids, annotations or
// `implements`.
func (b *Builder) BuildInterface() (*Interface, error) {
	if len(b.errs) > 0 {
		return nil, errors.Join(b.errs...)
	}
	switch {
	case len(b.retired) > 0:
		return nil, fmt.Errorf("interface %s: an interface has no retired ids", b.name)
	case len(b.annotations) > 0:
		return nil, fmt.Errorf("interface %s: an interface has no annotations", b.name)
	case b.implements != nil:
		return nil, fmt.Errorf("interface %s: an interface implements nothing", b.name)
	}
	i := &Interface{Name: b.name, Version: b.version}
	i.Types, i.Services, i.Sigils = b.defs()
	i = i.Canonical()
	if err := i.Validate(); err != nil {
		return nil, err
	}
	return i, nil
}

// Camel turns a snake_case name into camelCase, as `case = camel` does:
// set_secret is setSecret, confirm_within_ms is confirmWithinMs. A name
// without underscores is kept.
func Camel(name string) string {
	parts := strings.Split(name, "_")
	var sb strings.Builder
	sb.WriteString(parts[0])
	for _, p := range parts[1:] {
		if p == "" {
			continue
		}
		sb.WriteString(strings.ToUpper(p[:1]) + p[1:])
	}
	return sb.String()
}
