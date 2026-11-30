package sparrowschema

import (
	"bytes"
	"fmt"
	"strings"
)

// IsNodeID reports whether s follows the node-id grammar,
// [a-z0-9-]+(\.[a-z0-9-]+)* (core 6.1).
func IsNodeID(s string) bool {
	if s == "" {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// IsFacetName reports whether s is a facet name: the node-id grammar,
// with an optional "<peer-id>/" prefix that an importing hub adds (10.8).
func IsFacetName(s string) bool {
	if peer, local, ok := strings.Cut(s, "/"); ok {
		return IsNodeID(peer) && IsNodeID(local)
	}
	return IsNodeID(s)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// index holds the definitions of a facet or interface by id.
type index struct {
	types   map[uint64]*TypeDef
	sigils  map[uint64]*Sigil
	methods map[uint64]*Method
	svcs    map[uint64]*Service
}

func newIndex() *index {
	return &index{map[uint64]*TypeDef{}, map[uint64]*Sigil{}, map[uint64]*Method{}, map[uint64]*Service{}}
}

func buildIndex(types []TypeDef, services []Service, sigils []Sigil) *index {
	ix := newIndex()
	for i := range types {
		ix.types[types[i].ID] = &types[i]
	}
	for i := range sigils {
		ix.sigils[sigils[i].ID] = &sigils[i]
	}
	for i := range services {
		s := &services[i]
		ix.svcs[s.ID] = s
		for j := range s.Methods {
			ix.methods[s.Methods[j].ID] = &s.Methods[j]
		}
	}
	return ix
}

func annotationsHaveFloat(a Annotations) bool {
	for _, v := range a {
		if ContainsFloat(v) {
			return true
		}
	}
	return false
}

func defsHaveFloat(types []TypeDef, services []Service, sigils []Sigil) bool {
	for i := range types {
		if annotationsHaveFloat(types[i].Annotations) {
			return true
		}
		for j := range types[i].Fields {
			if annotationsHaveFloat(types[i].Fields[j].Annotations) {
				return true
			}
		}
	}
	for i := range services {
		if annotationsHaveFloat(services[i].Annotations) {
			return true
		}
		for j := range services[i].Methods {
			if annotationsHaveFloat(services[i].Methods[j].Annotations) {
				return true
			}
		}
	}
	for i := range sigils {
		if annotationsHaveFloat(sigils[i].Annotations) {
			return true
		}
	}
	return false
}

func checkASCIINames(where string, types []TypeDef, services []Service, sigils []Sigil) error {
	bad := func(what, n string) error {
		return errorf(CodeInvalidName, "%s: %s name %q isn't ASCII", where, what, n)
	}
	for i := range types {
		if !isASCII(types[i].Name) {
			return bad("type", types[i].Name)
		}
		for j := range types[i].Fields {
			if !isASCII(types[i].Fields[j].Name) {
				return bad("field or variant", types[i].Fields[j].Name)
			}
		}
	}
	for i := range services {
		if !isASCII(services[i].Name) {
			return bad("service", services[i].Name)
		}
		for j := range services[i].Methods {
			if !isASCII(services[i].Methods[j].Name) {
				return bad("method", services[i].Methods[j].Name)
			}
		}
	}
	for i := range sigils {
		if !isASCII(sigils[i].Name) {
			return bad("sigil", sigils[i].Name)
		}
	}
	return nil
}

// validateDefs checks the definitions of one facet or interface: ASCII
// names; ids not reserved, duplicated or retired; every reference
// resolving within it, references inside tombstones excepted; sigil kinds
// and names; streams only as a method's whole input or output; the End
// flags; and notifications (core 6.1 to 6.5).
func validateDefs(where string, types []TypeDef, services []Service, sigils []Sigil, retired []Retired) (*index, error) {
	if err := checkASCIINames(where, types, services, sigils); err != nil {
		return nil, err
	}
	ret := map[Retired]bool{}
	for _, r := range retired {
		if r.Space > SpaceSigil {
			return nil, errorf(CodeBadRetiredEntry, "%s: retired space %d", where, r.Space)
		}
		ret[r] = true
	}
	ix := newIndex()
	for i := range types {
		t := &types[i]
		switch {
		case t.ID < FirstFreeType:
			return nil, errorf(CodeReservedID, "%s: type %d is reserved", where, t.ID)
		case ix.types[t.ID] != nil:
			return nil, errorf(CodeDuplicateID, "%s: type %d is defined twice", where, t.ID)
		case ret[Retired{SpaceType, t.ID}]:
			return nil, errorf(CodeRetiredIDReused, "%s: type %d is retired", where, t.ID)
		case t.Kind > KindAlias:
			return nil, errorf(CodeMalformed, "%s: type %d has unknown kind %d", where, t.ID, t.Kind)
		}
		ix.types[t.ID] = t
	}
	names := map[string]bool{}
	for i := range sigils {
		s := &sigils[i]
		switch {
		case s.ID < FirstFreeSigil:
			return nil, errorf(CodeReservedID, "%s: sigil %d is reserved", where, s.ID)
		case ix.sigils[s.ID] != nil:
			return nil, errorf(CodeDuplicateID, "%s: sigil %d is defined twice", where, s.ID)
		case ret[Retired{SpaceSigil, s.ID}]:
			return nil, errorf(CodeRetiredIDReused, "%s: sigil %d is retired", where, s.ID)
		case s.Kind > SigilSymbol:
			return nil, errorf(CodeBadSigilKind, "%s: sigil %d has kind %d", where, s.ID, s.Kind)
		}
		ix.sigils[s.ID] = s
	}
	for i := range sigils {
		if names[sigils[i].Name] {
			return nil, errorf(CodeDuplicateSigilName, "%s: sigil %d is named %q like another", where, sigils[i].ID, sigils[i].Name)
		}
		names[sigils[i].Name] = true
	}
	for i := range services {
		s := &services[i]
		if ix.svcs[s.ID] != nil {
			return nil, errorf(CodeDuplicateID, "%s: service %d is defined twice", where, s.ID)
		}
		if ret[Retired{SpaceService, s.ID}] {
			return nil, errorf(CodeRetiredIDReused, "%s: service %d is retired", where, s.ID)
		}
		ix.svcs[s.ID] = s
		for j := range s.Methods {
			m := &s.Methods[j]
			if ix.methods[m.ID] != nil {
				return nil, errorf(CodeDuplicateID, "%s: method %d is defined twice", where, m.ID)
			}
			if ret[Retired{SpaceMethod, m.ID}] {
				return nil, errorf(CodeRetiredIDReused, "%s: method %d is retired", where, m.ID)
			}
			ix.methods[m.ID] = m
		}
	}

	var check func(r TypeRef, at string, top bool) error
	check = func(r TypeRef, at string, top bool) error {
		switch r.Kind {
		case RefNamed:
			switch {
			case r.ID >= FirstReservedBuiltinType && r.ID <= LastReservedBuiltinType:
				return errorf(CodeReservedTypeID, "%s refers to type %d; TypeIds 12-31 are reserved for later built-ins", at, r.ID)
			case r.ID <= MaxBuiltinType || ix.types[r.ID] != nil:
				return nil
			}
			return errorf(CodeDanglingReference, "%s refers to type %d, which this facet doesn't define", at, r.ID)
		case RefList, RefOptional:
			if r.Elem == nil {
				return errorf(CodeBadTypeRef, "%s", at)
			}
			return check(*r.Elem, at, false)
		case RefMap:
			if r.Key == nil || r.Elem == nil {
				return errorf(CodeBadTypeRef, "%s", at)
			}
			if err := check(*r.Key, at, false); err != nil {
				return err
			}
			return check(*r.Elem, at, false)
		case RefStream:
			if !top {
				return errorf(CodeStreamMisplaced, "%s: [3, T] is allowed only as a method's whole input or output", at)
			}
			if r.Elem == nil {
				return errorf(CodeBadTypeRef, "%s", at)
			}
			return check(*r.Elem, at, false)
		case RefByteStream:
			return nil
		}
		return errorf(CodeBadTypeRef, "%s", at)
	}
	enumOf := map[uint64]uint64{}
	for i := range types {
		t := &types[i]
		at := fmt.Sprintf("%s: type %d", where, t.ID)
		switch t.Kind {
		case KindStruct, KindUnion:
			tags := map[uint64]bool{}
			for j := range t.Fields {
				f := &t.Fields[j]
				if tags[f.Tag] {
					return nil, errorf(CodeDuplicateID, "%s: tag %d appears twice", at, f.Tag)
				}
				tags[f.Tag] = true
				if f.Removed() {
					continue // a tombstone is never encoded, and refers to nothing
				}
				if err := check(f.Type, at, false); err != nil {
					return nil, err
				}
			}
		case KindEnum:
			seen := map[uint64]bool{}
			for _, v := range t.Values {
				if seen[v] {
					return nil, errorf(CodeDuplicateID, "%s lists sigil %d twice", at, v)
				}
				seen[v] = true
				if s := ix.sigils[v]; s == nil || s.Kind != SigilEnumValue {
					return nil, errorf(CodeDanglingReference, "%s lists sigil %d, which isn't a kind-0 sigil of this facet", at, v)
				}
				if other, ok := enumOf[v]; ok {
					return nil, errorf(CodeSigilInTwoEnums, "%s lists sigil %d, a value of type %d too", at, v, other)
				}
				enumOf[v] = t.ID
			}
		case KindAlias:
			if err := check(t.Target, at, false); err != nil {
				return nil, err
			}
		}
	}
	for i := range services {
		for j := range services[i].Methods {
			m := &services[i].Methods[j]
			at := fmt.Sprintf("%s: method %d", where, m.ID)
			if err := check(m.Input, at, true); err != nil {
				return nil, err
			}
			if err := check(m.Output, at, true); err != nil {
				return nil, err
			}
			for _, e := range m.Errors {
				if e < 32 {
					continue // a core status code
				}
				if s := ix.sigils[e]; s == nil || s.Kind != SigilError {
					return nil, errorf(CodeDanglingReference, "%s lists error %d, which isn't a kind-1 sigil of this facet", at, e)
				}
			}
			if m.Flags&MethodNotification != 0 {
				if !m.Output.Equal(Named(TypeUnit)) {
					return nil, errorf(CodeInvalidNotification, "%s: a notification (flag 0x2) has output unit", at)
				}
				if ReachesByteStream(m.Input, ix.types) {
					return nil, errorf(CodeInvalidNotification, "%s: a notification (flag 0x2) has no [4] in its input", at)
				}
			}
			if NeedsEnd(m.Input, ix.types) && m.Flags&MethodInputEnd == 0 {
				return nil, errorf(CodeMissingEndFlag, "%s: the input is a stream or reaches [4], so it needs flag 0x8", at)
			}
			if NeedsEnd(m.Output, ix.types) && m.Flags&MethodOutputEnd == 0 {
				return nil, errorf(CodeMissingEndFlag, "%s: the output is a stream or reaches [4], so it needs flag 0x10", at)
			}
		}
	}
	return ix, nil
}

// NeedsEnd reports whether a method half of this type is finished by End:
// it's a stream, or reaches [4], following the referenced types
// (tombstones excepted).
func NeedsEnd(r TypeRef, types map[uint64]*TypeDef) bool {
	return r.Kind == RefStream || ReachesByteStream(r, types)
}

// ReachesByteStream reports whether [4] is reachable from r.
func ReachesByteStream(r TypeRef, types map[uint64]*TypeDef) bool {
	return reaches(r, types, map[uint64]bool{})
}

func reaches(r TypeRef, types map[uint64]*TypeDef, seen map[uint64]bool) bool {
	switch r.Kind {
	case RefByteStream:
		return true
	case RefMap:
		return r.Key != nil && reaches(*r.Key, types, seen) || r.Elem != nil && reaches(*r.Elem, types, seen)
	case RefList, RefOptional, RefStream:
		return r.Elem != nil && reaches(*r.Elem, types, seen)
	}
	t := types[r.ID]
	if t == nil || seen[r.ID] {
		return false
	}
	seen[r.ID] = true
	switch t.Kind {
	case KindStruct, KindUnion:
		for i := range t.Fields {
			if !t.Fields[i].Removed() && reaches(t.Fields[i].Type, types, seen) {
				return true
			}
		}
	case KindAlias:
		return reaches(t.Target, types, seen)
	}
	return false
}

// TypeIndex returns the facet's types by id.
func (f *Facet) TypeIndex() map[uint64]*TypeDef { return buildIndex(f.Types, nil, nil).types }

// Validate checks a facet on its own: no floats, the facet-name grammar
// and the rules of its definitions. The facet id rules depend on the
// schema; Schema.Validate checks them.
func (f *Facet) Validate() error {
	_, err := f.validate()
	return err
}

func (f *Facet) validate() (*index, error) {
	where := fmt.Sprintf("facet %d", f.ID)
	if annotationsHaveFloat(f.Annotations) || defsHaveFloat(f.Types, f.Services, f.Sigils) {
		return nil, errorf(CodeFloat, "%s contains a float", where)
	}
	if !IsFacetName(f.Name) {
		return nil, errorf(CodeInvalidName, "%s: facet name %q doesn't follow the facet-name grammar", where, f.Name)
	}
	return validateDefs(where, f.Types, f.Services, f.Sigils, f.Retired)
}

// Validate checks an interface: its definitions, and that it holds exactly
// the types and sigils its services reach, not counting references inside
// tombstones (core 6.5).
func (i *Interface) Validate() error {
	if defsHaveFloat(i.Types, i.Services, i.Sigils) {
		return errorf(CodeFloat, "the interface contains a float")
	}
	ix, err := validateDefs("interface", i.Types, i.Services, i.Sigils, nil)
	if err != nil {
		return err
	}
	types, sigils := reached(ix)
	for j := range i.Types {
		if !types[i.Types[j].ID] {
			return errorf(CodeInterfaceNotClosed, "type %d isn't reached from the interface's services", i.Types[j].ID)
		}
	}
	for j := range i.Sigils {
		if !sigils[i.Sigils[j].ID] {
			return errorf(CodeInterfaceNotClosed, "sigil %d isn't reached from the interface's services", i.Sigils[j].ID)
		}
	}
	return nil
}

// reached returns the types and sigils the methods of ix reach.
func reached(ix *index) (types, sigils map[uint64]bool) {
	types, sigils = map[uint64]bool{}, map[uint64]bool{}
	var walk func(r TypeRef)
	walk = func(r TypeRef) {
		switch r.Kind {
		case RefMap:
			walk(*r.Key)
			walk(*r.Elem)
			return
		case RefList, RefOptional, RefStream:
			walk(*r.Elem)
			return
		case RefByteStream:
			return
		}
		t := ix.types[r.ID]
		if t == nil || types[r.ID] {
			return
		}
		types[r.ID] = true
		switch t.Kind {
		case KindStruct, KindUnion:
			for j := range t.Fields {
				if !t.Fields[j].Removed() {
					walk(t.Fields[j].Type)
				}
			}
		case KindEnum:
			for _, v := range t.Values {
				sigils[v] = true
			}
		case KindAlias:
			walk(t.Target)
		}
	}
	for _, m := range ix.methods {
		walk(m.Input)
		walk(m.Output)
		for _, e := range m.Errors {
			sigils[e] = true
		}
	}
	return types, sigils
}

// ValidateOptions select the schema checks.
type ValidateOptions struct {
	// AllowUnsorted skips the check that the facets are listed sorted by
	// id, for a schema built locally rather than received.
	AllowUnsorted bool
}

// Validate checks a received schema document (core 6.1, and 6.6 rule 3):
// the format, no floats, facets listed sorted by id, unique facet ids and
// names, no reserved facet id but 1, facet 1 matching sparrow.web by name
// and facet hash, and every facet valid.
func (s *Schema) Validate() error { return s.ValidateWith(ValidateOptions{}) }

// ValidateWith is Validate with options.
func (s *Schema) ValidateWith(o ValidateOptions) error {
	if s.Format != Format {
		return errorf(CodeUnsupportedFormat, "schema format %d, want %d", s.Format, Format)
	}
	if annotationsHaveFloat(s.Annotations) {
		return errorf(CodeFloat, "the schema contains a float")
	}
	for i := range s.Facets {
		f := &s.Facets[i]
		if annotationsHaveFloat(f.Annotations) || defsHaveFloat(f.Types, f.Services, f.Sigils) {
			return errorf(CodeFloat, "the schema contains a float")
		}
	}
	if !o.AllowUnsorted {
		for i := 1; i < len(s.Facets); i++ {
			a, b := s.Facets[i-1].ID, s.Facets[i].ID
			if a == b {
				return errorf(CodeDuplicateFacetID, "facet %d is listed twice", b)
			}
			if a > b {
				return errorf(CodeFacetsNotSorted, "facet %d is listed after facet %d", b, a)
			}
		}
	}
	ids := map[uint64]bool{}
	names := map[string]bool{}
	for i := range s.Facets {
		f := &s.Facets[i]
		if ids[f.ID] {
			return errorf(CodeDuplicateFacetID, "facet %d is listed twice", f.ID)
		}
		if names[f.Name] {
			return errorf(CodeDuplicateFacetName, "%q is listed twice", f.Name)
		}
		ids[f.ID], names[f.Name] = true, true
		if f.ID < FirstFreeFacet && f.ID != WebFacetID {
			return errorf(CodeReservedFacetID, "facet %d (%q): ids 0 and 2-15 are reserved", f.ID, f.Name)
		}
		if f.ID == WebFacetID {
			ok, err := IsWebFacet(f)
			if err != nil {
				return err
			}
			if !ok {
				return errorf(CodeFacet1Mismatch, "facet 1 doesn't match sparrow.web by name and facet hash")
			}
		}
		if err := f.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// IsWebFacet reports whether f is sparrow.web by name and facet hash.
func IsWebFacet(f *Facet) (bool, error) {
	h, err := f.Hash()
	if err != nil {
		return false, err
	}
	return f.Name == WebFacetName && bytes.Equal(h, WebFacetHash()), nil
}
