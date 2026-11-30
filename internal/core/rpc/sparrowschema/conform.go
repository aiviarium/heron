package sparrowschema

import (
	"bytes"
	"fmt"
)

// Mismatch names the first definition of an interface that a facet
// doesn't match: a type, service or sigil, or a method (SpaceMethod).
type Mismatch struct {
	Space Space
	ID    uint64
}

func (m *Mismatch) Error() string {
	return fmt.Sprintf("the facet doesn't implement the interface: %v %d differs", m.Space, m.ID)
}

// Wire shapes (core 6.5): the canonical encoding of a definition with
// every name "", every annotations map {}, the hint flags cleared (method
// 0x1 and 0x4, field 0x2), and for a service, its methods left out.

// TypeShape returns the wire shape of a type definition.
func TypeShape(t *TypeDef) []byte {
	c := t.clone()
	sortDefs([]TypeDef{c}, nil, nil)
	c.Name, c.Annotations = "", nil
	for i := range c.Fields {
		f := &c.Fields[i]
		f.Name, f.Annotations = "", nil
		if c.Kind == KindStruct {
			f.Flags &^= FieldDeprecated
		}
	}
	w := &writer{}
	w.typeDef(&c)
	return w.b
}

// ServiceShape returns the wire shape of a service: [id, "", {}].
func ServiceShape(s *Service) []byte {
	return appendMapHead(appendText(appendUint(appendArrayHead(nil, 3), s.ID), ""), 0)
}

// MethodShape returns the wire shape of a method.
func MethodShape(m *Method) []byte {
	c := m.clone()
	sortUints(c.Errors)
	c.Name, c.Annotations = "", nil
	c.Flags &^= MethodHintFlags
	w := &writer{}
	w.method(&c)
	return w.b
}

// SigilShape returns the wire shape of a sigil.
func SigilShape(s *Sigil) []byte {
	c := *s
	c.Name, c.Annotations = "", nil
	w := &writer{}
	w.sigil(&c)
	return w.b
}

// Conforms reports whether a facet implements an interface (core 6.5):
// every type, sigil and service of the interface is in the facet with the
// same id and wire shape, and every method of each interface service is in
// the facet's service of the same id, with the same id and wire shape. The
// facet may add definitions, methods included. It returns the first
// mismatch in the order types, services (each followed by its methods),
// sigils; nil when the facet conforms.
func Conforms(f *Facet, iface *Interface) *Mismatch {
	fc, ic := f.Canonical(), iface.Canonical()
	fx := buildIndex(fc.Types, fc.Services, fc.Sigils)
	for i := range ic.Types {
		t := &ic.Types[i]
		ft := fx.types[t.ID]
		if ft == nil || !bytes.Equal(TypeShape(t), TypeShape(ft)) {
			return &Mismatch{SpaceType, t.ID}
		}
	}
	for i := range ic.Services {
		s := &ic.Services[i]
		fs := fx.svcs[s.ID]
		if fs == nil || !bytes.Equal(ServiceShape(s), ServiceShape(fs)) {
			return &Mismatch{SpaceService, s.ID}
		}
		for j := range s.Methods {
			m := &s.Methods[j]
			var fm *Method
			for k := range fs.Methods {
				if fs.Methods[k].ID == m.ID {
					fm = &fs.Methods[k]
				}
			}
			if fm == nil || !bytes.Equal(MethodShape(m), MethodShape(fm)) {
				return &Mismatch{SpaceMethod, m.ID}
			}
		}
	}
	for i := range ic.Sigils {
		s := &ic.Sigils[i]
		fs := fx.sigils[s.ID]
		if fs == nil || !bytes.Equal(SigilShape(s), SigilShape(fs)) {
			return &Mismatch{SpaceSigil, s.ID}
		}
	}
	return nil
}

// VerifyImplements checks a facet's `implements` against an interface: the
// hash it names is the interface hash, and the facet conforms. A facet
// that names none passes.
func VerifyImplements(f *Facet, iface *Interface) error {
	if f.Implements == nil {
		return nil
	}
	h, err := iface.Hash()
	if err != nil {
		return err
	}
	if !bytes.Equal(h, f.Implements) {
		return errorf(CodeImplementsMismatch, "facet %d names interface %x, not %x", f.ID, f.Implements, h)
	}
	if m := Conforms(f, iface); m != nil {
		return errorf(CodeImplementsMismatch, "facet %d: %v %d doesn't match the interface", f.ID, m.Space, m.ID)
	}
	return nil
}
