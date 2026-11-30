package sparrowschema

import (
	"fmt"
	"sort"
	"strings"
)

// Major returns the major version of a facet: the first number of its
// version, 0 included (core 6.7).
func Major(version string) string {
	m, _, _ := strings.Cut(version, ".")
	return m
}

// Compatible checks that nw may replace old in place (core 6.7, and 6.6
// rule 2): the same name and major version; retired only grows, and lists
// every id nw drops; a type keeps its kind, a struct its sparse flag, an
// alias its target; members keep their tags, types and optionality, only
// optional fields and variants become tombstones, a tombstone never
// changes apart from its name and annotations, and a new field is
// optional; an enum keeps its values; a method keeps its input, output
// and flags 0x2, 0x8 and 0x10; a sigil keeps its kind. Both versions must
// be valid facets.
func Compatible(old, nw *Facet) error {
	id := old.ID
	if old.Name != nw.Name {
		return errorf(CodeFacetRenamed, "facet %d: %q became %q", id, old.Name, nw.Name)
	}
	if Major(old.Version) != Major(nw.Version) {
		return errorf(CodeMajorVersionChanged, "facet %d: %s became %s; a new major version is a new facet", id, old.Version, nw.Version)
	}
	newRet := map[Retired]bool{}
	for _, r := range nw.Retired {
		newRet[r] = true
	}
	for _, r := range old.Retired {
		if !newRet[r] {
			return errorf(CodeRetiredNotCarriedOver, "facet %d: retired [%d, %d] is missing", id, r.Space, r.ID)
		}
	}
	oi, err := old.validate()
	if err != nil {
		return err
	}
	ni, err := nw.validate()
	if err != nil {
		return err
	}
	dropped := func(space Space, x uint64) error {
		if !newRet[Retired{space, x}] {
			return errorf(CodeDroppedIDNotRetired, "facet %d: [%d, %d] was removed but isn't retired", id, space, x)
		}
		return nil
	}
	for _, tid := range sortedKeys(oi.types) {
		nt, ok := ni.types[tid]
		if !ok {
			if err := dropped(SpaceType, tid); err != nil {
				return err
			}
			continue
		}
		if err := typeCompatible(id, oi.types[tid], nt); err != nil {
			return err
		}
	}
	for _, sid := range sortedKeys(oi.svcs) {
		if _, ok := ni.svcs[sid]; !ok {
			if err := dropped(SpaceService, sid); err != nil {
				return err
			}
		}
	}
	for _, mid := range sortedKeys(oi.methods) {
		om := oi.methods[mid]
		nm, ok := ni.methods[mid]
		if !ok {
			if err := dropped(SpaceMethod, mid); err != nil {
				return err
			}
			continue
		}
		if !om.Input.Equal(nm.Input) || !om.Output.Equal(nm.Output) || om.Flags&MethodFixedFlags != nm.Flags&MethodFixedFlags {
			return errorf(CodeIncompatibleChange, "facet %d: method %d changed its input, output or flags 0x2, 0x8, 0x10", id, mid)
		}
	}
	for _, sid := range sortedKeys(oi.sigils) {
		ns, ok := ni.sigils[sid]
		if !ok {
			if err := dropped(SpaceSigil, sid); err != nil {
				return err
			}
			continue
		}
		if ns.Kind != oi.sigils[sid].Kind {
			return errorf(CodeIncompatibleChange, "facet %d: sigil %d changed its kind", id, sid)
		}
	}
	return nil
}

func sortedKeys[V any](m map[uint64]V) []uint64 {
	out := make([]uint64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func typeCompatible(fid uint64, ot, nt *TypeDef) error {
	bad := func(f string, args ...any) error {
		return errorf(CodeIncompatibleChange, "facet %d: type %d: %s", fid, ot.ID, fmt.Sprintf(f, args...))
	}
	if ot.Kind != nt.Kind {
		return bad("its kind changed")
	}
	switch ot.Kind {
	case KindStruct, KindUnion:
		isStruct := ot.Kind == KindStruct
		if isStruct && ot.Flags&StructSparse != nt.Flags&StructSparse {
			return bad("its sparse flag changed")
		}
		byTag := map[uint64]*Field{}
		for i := range nt.Fields {
			byTag[nt.Fields[i].Tag] = &nt.Fields[i]
		}
		had := map[uint64]bool{}
		for i := range ot.Fields {
			of := &ot.Fields[i]
			had[of.Tag] = true
			nf, ok := byTag[of.Tag]
			if !ok {
				return bad("tag %d disappeared; a removed member stays as a tombstone", of.Tag)
			}
			switch oRem, nRem := of.Removed(), nf.Removed(); {
			case oRem && !nRem:
				return bad("tag %d was reused after its removal", of.Tag)
			case oRem && nRem:
				if !of.Type.Equal(nf.Type) || of.Flags != nf.Flags {
					return bad("tombstone %d changed its type or flags", of.Tag)
				}
			case nRem:
				if isStruct && !of.Optional() {
					return bad("required field %d was removed", of.Tag)
				}
				if !of.Type.Equal(nf.Type) {
					return bad("tag %d changed its type as it became a tombstone", of.Tag)
				}
			default:
				if !of.Type.Equal(nf.Type) {
					return bad("tag %d changed its type", of.Tag)
				}
				if isStruct && of.Optional() != nf.Optional() {
					return bad("field %d changed between optional and required", of.Tag)
				}
			}
		}
		if isStruct {
			for i := range nt.Fields {
				nf := &nt.Fields[i]
				if !had[nf.Tag] && !nf.Optional() && !nf.Removed() {
					return bad("new field %d is required", nf.Tag)
				}
			}
		}
	case KindEnum:
		has := map[uint64]bool{}
		for _, v := range nt.Values {
			has[v] = true
		}
		for _, v := range ot.Values {
			if !has[v] {
				return bad("enum value %d was removed", v)
			}
		}
	case KindAlias:
		if !ot.Target.Equal(nt.Target) {
			return bad("its alias target changed")
		}
	}
	return nil
}
