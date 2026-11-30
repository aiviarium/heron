package sparrowschema

import (
	"crypto/sha256"
	"fmt"
	"sort"
)

// HashLen is the length of a Sparrow hash: 0x01 || SHA-256.
const HashLen = 33

// HashAlgSHA256 is the leading byte of a hash that names SHA-256.
const HashAlgSHA256 = 0x01

// Hash returns 0x01 || SHA-256(b), the form of every Sparrow hash.
func Hash(b []byte) []byte {
	s := sha256.Sum256(b)
	return append([]byte{HashAlgSHA256}, s[:]...)
}

// --- copies -----------------------------------------------------------------

func (a Annotations) clone() Annotations {
	if a == nil {
		return nil
	}
	c := make(Annotations, len(a))
	for k, v := range a {
		c[k] = v
	}
	return c
}

func (r TypeRef) clone() TypeRef {
	c := r
	if r.Elem != nil {
		e := r.Elem.clone()
		c.Elem = &e
	}
	if r.Key != nil {
		k := r.Key.clone()
		c.Key = &k
	}
	return c
}

func (t *TypeDef) clone() TypeDef {
	c := *t
	c.Fields = make([]Field, len(t.Fields))
	for i, f := range t.Fields {
		f.Type = f.Type.clone()
		f.Annotations = f.Annotations.clone()
		c.Fields[i] = f
	}
	c.Values = append([]uint64{}, t.Values...)
	c.Target = t.Target.clone()
	c.Annotations = t.Annotations.clone()
	return c
}

func (m *Method) clone() Method {
	c := *m
	c.Input, c.Output = m.Input.clone(), m.Output.clone()
	c.Errors = append([]uint64{}, m.Errors...)
	c.Annotations = m.Annotations.clone()
	return c
}

func (s *Service) clone() Service {
	c := *s
	c.Methods = make([]Method, len(s.Methods))
	for i := range s.Methods {
		c.Methods[i] = s.Methods[i].clone()
	}
	c.Annotations = s.Annotations.clone()
	return c
}

func cloneDefs(types []TypeDef, services []Service, sigils []Sigil) ([]TypeDef, []Service, []Sigil) {
	t := make([]TypeDef, len(types))
	for i := range types {
		t[i] = types[i].clone()
	}
	s := make([]Service, len(services))
	for i := range services {
		s[i] = services[i].clone()
	}
	g := make([]Sigil, len(sigils))
	for i, x := range sigils {
		x.Annotations = x.Annotations.clone()
		g[i] = x
	}
	return t, s, g
}

// Clone returns a deep copy of the facet.
func (f *Facet) Clone() *Facet {
	c := *f
	c.Types, c.Services, c.Sigils = cloneDefs(f.Types, f.Services, f.Sigils)
	if f.Implements != nil {
		c.Implements = append([]byte{}, f.Implements...)
	}
	c.Retired = append([]Retired{}, f.Retired...)
	c.Annotations = f.Annotations.clone()
	return &c
}

// Clone returns a deep copy of the interface.
func (i *Interface) Clone() *Interface {
	c := *i
	c.Types, c.Services, c.Sigils = cloneDefs(i.Types, i.Services, i.Sigils)
	return &c
}

// Clone returns a deep copy of the schema.
func (s *Schema) Clone() *Schema {
	c := *s
	c.Facets = make([]Facet, len(s.Facets))
	for i := range s.Facets {
		c.Facets[i] = *s.Facets[i].Clone()
	}
	c.Annotations = s.Annotations.clone()
	return &c
}

// --- canonical form (core 6.6) ---------------------------------------------

func sortUints(xs []uint64) { sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] }) }

// sortDefs sorts types, services and sigils by id, methods by id within
// their service, fields and variants by tag, and enum values and errors by
// sigil id. Every other array keeps its order.
func sortDefs(types []TypeDef, services []Service, sigils []Sigil) {
	sort.SliceStable(types, func(i, j int) bool { return types[i].ID < types[j].ID })
	for i := range types {
		t := &types[i]
		sort.SliceStable(t.Fields, func(a, b int) bool { return t.Fields[a].Tag < t.Fields[b].Tag })
		sortUints(t.Values)
	}
	sort.SliceStable(services, func(i, j int) bool { return services[i].ID < services[j].ID })
	for i := range services {
		ms := services[i].Methods
		sort.SliceStable(ms, func(a, b int) bool { return ms[a].ID < ms[b].ID })
		for j := range ms {
			sortUints(ms[j].Errors)
		}
	}
	sort.SliceStable(sigils, func(i, j int) bool { return sigils[i].ID < sigils[j].ID })
}

func sortRetired(r []Retired) {
	sort.SliceStable(r, func(i, j int) bool {
		if r[i].Space != r[j].Space {
			return r[i].Space < r[j].Space
		}
		return r[i].ID < r[j].ID
	})
}

// Canonical returns a sorted deep copy of the facet.
func (f *Facet) Canonical() *Facet {
	c := f.Clone()
	sortDefs(c.Types, c.Services, c.Sigils)
	sortRetired(c.Retired)
	return c
}

// Canonical returns a sorted deep copy of the interface.
func (i *Interface) Canonical() *Interface {
	c := i.Clone()
	sortDefs(c.Types, c.Services, c.Sigils)
	return c
}

// Canonical returns a sorted deep copy of the schema, facets by id.
func (s *Schema) Canonical() *Schema {
	c := s.Clone()
	for i := range c.Facets {
		f := &c.Facets[i]
		sortDefs(f.Types, f.Services, f.Sigils)
		sortRetired(f.Retired)
	}
	sort.SliceStable(c.Facets, func(i, j int) bool { return c.Facets[i].ID < c.Facets[j].ID })
	return c
}

// CanonicalBytes returns the canonical facet in Core Deterministic
// Encoding.
func (f *Facet) CanonicalBytes() ([]byte, error) {
	w := &writer{}
	w.facet(f.Canonical())
	return w.b, w.err
}

// HashInput returns what the facet hash covers: the canonical facet with
// its id 0 and its name "".
func (f *Facet) HashInput() ([]byte, error) {
	c := f.Canonical()
	c.ID, c.Name = 0, ""
	w := &writer{}
	w.facet(c)
	return w.b, w.err
}

// Hash returns the facet hash, the same under any facet id or name.
func (f *Facet) Hash() ([]byte, error) {
	b, err := f.HashInput()
	if err != nil {
		return nil, err
	}
	return Hash(b), nil
}

// CanonicalBytes returns the canonical interface, which its hash covers.
func (i *Interface) CanonicalBytes() ([]byte, error) {
	w := &writer{}
	w.iface(i.Canonical())
	return w.b, w.err
}

// Hash returns the interface hash, which a facet names in `implements`.
func (i *Interface) Hash() ([]byte, error) {
	b, err := i.CanonicalBytes()
	if err != nil {
		return nil, err
	}
	return Hash(b), nil
}

// CanonicalBytes returns the canonical schema document: facets sorted by
// id, and each facet whose facet hash equals one listed before it written
// as a facet reference to the first such facet.
func (s *Schema) CanonicalBytes() ([]byte, error) {
	w := &writer{}
	w.schema(s.Canonical())
	return w.b, w.err
}

// HashInput returns what the schema hash covers,
// [format, name, version, [* [facet_id, facet_name, facet_hash]], annotations],
// with the entries sorted by facet id.
func (s *Schema) HashInput() ([]byte, error) {
	c := s.Canonical()
	w := &writer{}
	w.b = appendUint(appendArrayHead(w.b, 5), c.Format)
	w.b = appendText(appendText(w.b, c.Name), c.Version)
	w.b = appendArrayHead(w.b, len(c.Facets))
	for i := range c.Facets {
		f := &c.Facets[i]
		h, err := f.Hash()
		if err != nil {
			return nil, err
		}
		w.b = appendBytes(appendText(appendUint(appendArrayHead(w.b, 3), f.ID), f.Name), h)
	}
	w.annotations(c.Annotations)
	return w.b, w.err
}

// Hash returns the schema hash.
func (s *Schema) Hash() ([]byte, error) {
	b, err := s.HashInput()
	if err != nil {
		return nil, err
	}
	return Hash(b), nil
}

// --- encoding -----------------------------------------------------------------

// writer encodes schema structures as they are; the caller sorts them.
// Annotation maps are always written in Core Deterministic Encoding.
type writer struct {
	b   []byte
	err error
}

func (w *writer) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

func (w *writer) annotations(a Annotations) {
	m := make(map[string]any, len(a))
	for k, v := range a {
		m[k] = v
	}
	b, err := AppendValue(w.b, m)
	if err != nil {
		w.fail(errorf(CodeMalformed, "annotations: %v", err))
		w.b = appendMapHead(w.b, 0)
		return
	}
	w.b = b
}

func (w *writer) typeRef(r TypeRef) {
	switch r.Kind {
	case RefNamed:
		w.b = appendUint(w.b, r.ID)
		return
	case RefList, RefOptional, RefStream:
		op := map[RefKind]uint64{RefList: 0, RefOptional: 2, RefStream: 3}[r.Kind]
		w.b = appendUint(appendArrayHead(w.b, 2), op)
		w.elem(r.Elem)
		return
	case RefMap:
		w.b = appendUint(appendArrayHead(w.b, 3), 1)
		w.elem(r.Key)
		w.elem(r.Elem)
		return
	case RefByteStream:
		w.b = appendUint(appendArrayHead(w.b, 1), 4)
		return
	}
	w.fail(errorf(CodeBadTypeRef, "unknown type reference form %d", r.Kind))
	w.b = appendNull(w.b)
}

func (w *writer) elem(r *TypeRef) {
	if r == nil {
		w.fail(errorf(CodeBadTypeRef, "a type reference without its element"))
		w.b = appendNull(w.b)
		return
	}
	w.typeRef(*r)
}

func (w *writer) uints(xs []uint64) {
	w.b = appendArrayHead(w.b, len(xs))
	for _, x := range xs {
		w.b = appendUint(w.b, x)
	}
}

func (w *writer) typeDef(t *TypeDef) {
	n := 5
	if t.Kind == KindStruct {
		n = 6
	}
	w.b = appendUint(appendArrayHead(w.b, n), uint64(t.Kind))
	w.b = appendText(appendUint(w.b, t.ID), t.Name)
	switch t.Kind {
	case KindStruct, KindUnion:
		w.b = appendArrayHead(w.b, len(t.Fields))
		for i := range t.Fields {
			f := &t.Fields[i]
			w.b = appendText(appendUint(appendArrayHead(w.b, 5), f.Tag), f.Name)
			w.typeRef(f.Type)
			w.b = appendUint(w.b, f.Flags)
			w.annotations(f.Annotations)
		}
		if t.Kind == KindStruct {
			w.b = appendUint(w.b, t.Flags)
		}
	case KindEnum:
		w.uints(t.Values)
	case KindAlias:
		w.typeRef(t.Target)
	default:
		w.fail(errorf(CodeMalformed, "type %d has unknown kind %d", t.ID, t.Kind))
		w.b = appendNull(w.b)
	}
	w.annotations(t.Annotations)
}

func (w *writer) method(m *Method) {
	w.b = appendText(appendUint(appendArrayHead(w.b, 7), m.ID), m.Name)
	w.typeRef(m.Input)
	w.typeRef(m.Output)
	w.uints(m.Errors)
	w.b = appendUint(w.b, m.Flags)
	w.annotations(m.Annotations)
}

func (w *writer) service(s *Service) {
	w.b = appendText(appendUint(appendArrayHead(w.b, 4), s.ID), s.Name)
	w.b = appendArrayHead(w.b, len(s.Methods))
	for i := range s.Methods {
		w.method(&s.Methods[i])
	}
	w.annotations(s.Annotations)
}

func (w *writer) sigil(s *Sigil) {
	w.b = appendText(appendUint(appendArrayHead(w.b, 4), s.ID), s.Name)
	w.b = appendUint(w.b, uint64(s.Kind))
	w.annotations(s.Annotations)
}

func (w *writer) defs(types []TypeDef, services []Service, sigils []Sigil) {
	w.b = appendArrayHead(w.b, len(types))
	for i := range types {
		w.typeDef(&types[i])
	}
	w.b = appendArrayHead(w.b, len(services))
	for i := range services {
		w.service(&services[i])
	}
	w.b = appendArrayHead(w.b, len(sigils))
	for i := range sigils {
		w.sigil(&sigils[i])
	}
}

func (w *writer) facet(f *Facet) {
	w.b = appendUint(appendArrayHead(w.b, 9), f.ID)
	w.b = appendText(appendText(w.b, f.Name), f.Version)
	w.defs(f.Types, f.Services, f.Sigils)
	if f.Implements == nil {
		w.b = appendNull(w.b)
	} else {
		w.b = appendBytes(w.b, f.Implements)
	}
	w.b = appendArrayHead(w.b, len(f.Retired))
	for _, r := range f.Retired {
		w.b = appendUint(appendUint(appendArrayHead(w.b, 2), uint64(r.Space)), r.ID)
	}
	w.annotations(f.Annotations)
}

func (w *writer) iface(i *Interface) {
	w.b = appendText(appendText(appendArrayHead(w.b, 5), i.Name), i.Version)
	w.defs(i.Types, i.Services, i.Sigils)
}

func (w *writer) facetRef(id uint64, name string, same uint64) {
	w.b = appendUint(appendText(appendUint(appendArrayHead(w.b, 3), id), name), same)
}

func (w *writer) schema(s *Schema) {
	w.b = appendUint(appendArrayHead(w.b, 5), s.Format)
	w.b = appendText(appendText(w.b, s.Name), s.Version)
	w.b = appendArrayHead(w.b, len(s.Facets))
	first := map[string]uint64{} // facet hash -> the first facet listed with it
	for i := range s.Facets {
		f := &s.Facets[i]
		h, err := f.Hash()
		if err != nil {
			w.fail(err)
			return
		}
		if same, ok := first[string(h)]; ok {
			w.facetRef(f.ID, f.Name, same)
			continue
		}
		first[string(h)] = f.ID
		w.facet(f)
	}
	w.annotations(s.Annotations)
}

// Encode encodes the facet as it is, unsorted.
func (f *Facet) Encode() ([]byte, error) {
	w := &writer{}
	w.facet(f)
	return w.b, w.err
}

// Encode encodes the interface as it is, unsorted.
func (i *Interface) Encode() ([]byte, error) {
	w := &writer{}
	w.iface(i)
	return w.b, w.err
}

// Encode encodes the schema in list order, each facet with the definition
// of one listed before it written as a reference to the first such facet.
func (s *Schema) Encode() ([]byte, error) {
	w := &writer{}
	w.schema(s)
	return w.b, w.err
}

// Encode encodes a type reference.
func (r TypeRef) Encode() ([]byte, error) {
	w := &writer{}
	w.typeRef(r)
	return w.b, w.err
}

// EncodeFor encodes a delta to be applied to base (nil: an empty schema).
// A put whose facet has the facet hash of a facet in the schema at that
// point, base with the delta's earlier operations applied, is written as a
// facet reference to the first such facet (core 6.6).
func (d Delta) EncodeFor(base *Schema) ([]byte, error) {
	w := &writer{}
	at := newDefIndex()
	if base != nil {
		for i := range base.Facets {
			if err := at.put(&base.Facets[i]); err != nil {
				return nil, err
			}
		}
	}
	w.b = appendArrayHead(w.b, len(d))
	for _, op := range d {
		w.b = appendUint(appendArrayHead(w.b, 2), uint64(op.Op))
		switch op.Op {
		case OpPut:
			if op.Facet == nil {
				return nil, errorf(CodeMalformed, "a put without a facet")
			}
			at.remove(op.Facet.ID)
			c := op.Facet.Canonical()
			same, ok, err := at.find(c)
			if err != nil {
				return nil, err
			}
			if ok {
				w.facetRef(c.ID, c.Name, same)
			} else {
				w.facet(c)
			}
			if err := at.put(c); err != nil {
				return nil, err
			}
		case OpRemove:
			at.remove(op.FacetID)
			w.b = appendUint(w.b, op.FacetID)
		case OpAnnotations:
			w.annotations(op.Annotations)
		case OpVersion:
			w.b = appendText(w.b, op.Version)
		default:
			return nil, errorf(CodeUnknownDeltaOp, "delta op %d", op.Op)
		}
	}
	return w.b, w.err
}

// defIndex is the facets of a schema at one point of a delta, by id, with
// their hashes.
type defIndex struct {
	ids  []uint64
	hash map[uint64]string
}

func newDefIndex() *defIndex { return &defIndex{hash: map[uint64]string{}} }

func (x *defIndex) put(f *Facet) error {
	h, err := f.Hash()
	if err != nil {
		return err
	}
	if _, ok := x.hash[f.ID]; !ok {
		x.ids = append(x.ids, f.ID)
	}
	x.hash[f.ID] = string(h)
	return nil
}

func (x *defIndex) remove(id uint64) {
	if _, ok := x.hash[id]; !ok {
		return
	}
	delete(x.hash, id)
	for i, v := range x.ids {
		if v == id {
			x.ids = append(x.ids[:i], x.ids[i+1:]...)
			break
		}
	}
}

// find returns the lowest facet id with f's facet hash.
func (x *defIndex) find(f *Facet) (uint64, bool, error) {
	h, err := f.Hash()
	if err != nil {
		return 0, false, err
	}
	best, ok := uint64(0), false
	for _, id := range x.ids {
		if x.hash[id] == string(h) && (!ok || id < best) {
			best, ok = id, true
		}
	}
	return best, ok, nil
}

// String describes a delta operation, for messages.
func (op DeltaOp) String() string {
	switch op.Op {
	case OpPut:
		if op.Facet != nil {
			return fmt.Sprintf("put facet %d", op.Facet.ID)
		}
	case OpRemove:
		return fmt.Sprintf("remove facet %d", op.FacetID)
	case OpAnnotations:
		return "replace annotations"
	case OpVersion:
		return fmt.Sprintf("version %q", op.Version)
	}
	return fmt.Sprintf("op %d", op.Op)
}
