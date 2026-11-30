package rpc

// What `heron generate sparrow` writes, and the released versions it
// records. Each facet is written as its canonical CBOR, <facet>.sparrow,
// beside a readable JSON form, <facet>.json, with the ids the order gave;
// each interface as <interface>.interface.sparrow and .json; and the
// schema of every facet as schema.sparrow and schema.json, all under
// .heron/sparrow/.
//
// sparrow.lock, beside the tree's entry file and committed with it, holds
// each facet's readable form as released: generating writes a facet's
// entry when the lock has none for its version, and keeps it while the
// facet's version stays the same. The checker compares each facet with its
// entry, since ids follow the order written: a field dropped without a
// tombstone, or methods reordered, would move the ids peers of the
// released version read.

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/aiviarium/heron/internal/core/resolve"
	schema "github.com/aiviarium/heron/internal/core/rpc/sparrowschema"
)

// SparrowLockFile is the name of the lock beside a tree's entry file.
const SparrowLockFile = "sparrow.lock"

// SparrowLock is sparrow.lock: the released version of each facet.
type SparrowLock struct {
	Comment string         `json:"//"`
	Facets  []*LockedFacet `json:"facets"`
}

// LockedFacet is a facet's readable form, as generated and as the lock
// records it.
type LockedFacet struct {
	ID       uint64        `json:"id,omitempty"`
	Name     string        `json:"name"`
	Version  string        `json:"version"`
	Hash     string        `json:"hash"`
	Services []jsonService `json:"services"`
	Types    []jsonType    `json:"types"`
	Sigils   []jsonSigil   `json:"sigils"`
	Retired  []jsonRetired `json:"retired,omitempty"`
}

const lockComment = "Written by heron generate sparrow: each facet as released, which the checker compares the facet with. A facet's entry is kept while its version stays the same."

// facet returns a facet's entry, or nil.
func (l *SparrowLock) facet(name string) *LockedFacet {
	if l == nil {
		return nil
	}
	for _, f := range l.Facets {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// idOf is the space and id the released facet gave a type or sigil, by
// name.
func (f *LockedFacet) idOf(name string) (schema.Space, uint64, bool) {
	if f == nil {
		return 0, 0, false
	}
	for _, t := range f.Types {
		if t.Name == name {
			return schema.SpaceType, t.ID, true
		}
	}
	for _, s := range f.Sigils {
		if s.Name == name {
			return schema.SpaceSigil, s.ID, true
		}
	}
	return 0, 0, false
}

// sparrowLockPath is where a tree's sparrow.lock is, or "".
func sparrowLockPath(t *resolve.Tree) string {
	if t == nil || t.Entry == nil || t.Entry.ID.IsStd() || t.Entry.Expansion != nil {
		return ""
	}
	return filepath.Join(t.Entry.ID.Dir(), SparrowLockFile)
}

// readSparrowLock reads the tree's sparrow.lock, or nil.
func readSparrowLock(t *resolve.Tree) *SparrowLock {
	p := sparrowLockPath(t)
	if p == "" {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var l SparrowLock
	if json.Unmarshal(b, &l) != nil {
		return nil
	}
	return &l
}

type jsonService struct {
	ID      uint64       `json:"id"`
	Name    string       `json:"name"`
	Methods []jsonMethod `json:"methods"`
	Retired []uint64     `json:"retired,omitempty"`
}

type jsonMethod struct {
	ID     uint64   `json:"id"`
	Name   string   `json:"name"`
	Shape  string   `json:"shape,omitempty"`
	Input  string   `json:"input"`
	Output string   `json:"output"`
	Errors []uint64 `json:"errors"`
	Flags  []string `json:"flags"`
}

type jsonType struct {
	ID     uint64      `json:"id"`
	Kind   string      `json:"kind"`
	Name   string      `json:"name"`
	Sparse bool        `json:"sparse,omitempty"`
	Target string      `json:"target,omitempty"`
	Fields []jsonField `json:"fields,omitempty"`
	Values []uint64    `json:"values,omitempty"`
}

type jsonField struct {
	Tag        uint64 `json:"tag"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Optional   bool   `json:"optional,omitempty"`
	Deprecated bool   `json:"deprecated,omitempty"`
	Removed    bool   `json:"removed,omitempty"`
}

type jsonSigil struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type jsonRetired struct {
	Space string `json:"space"`
	ID    uint64 `json:"id"`
}

// refString writes a reference of a built definition, by the facet's
// type names.
func refString(r schema.TypeRef, types map[uint64]string) string {
	switch r.Kind {
	case schema.RefList:
		return "list<" + refString(*r.Elem, types) + ">"
	case schema.RefMap:
		return "map<" + refString(*r.Key, types) + ", " + refString(*r.Elem, types) + ">"
	case schema.RefOptional:
		return "optional<" + refString(*r.Elem, types) + ">"
	case schema.RefStream:
		return "stream<" + refString(*r.Elem, types) + ">"
	case schema.RefByteStream:
		return "bytestream"
	case schema.RefNamed:
	}
	if n, ok := types[r.ID]; ok {
		return n
	}
	if r.ID < uint64(len(builtinNames)) {
		return builtinNames[r.ID]
	}
	return strconv.FormatUint(r.ID, 10)
}

// readable is a facet's or interface's readable form.
func (f *SparrowFacet) readable() *LockedFacet {
	types, services, sigils := f.defs()
	out := &LockedFacet{ID: f.ID, Name: f.Name, Version: f.Version, Hash: f.HashHex(), Services: []jsonService{}, Types: []jsonType{}, Sigils: []jsonSigil{}}
	names := map[uint64]string{}
	for _, t := range types {
		names[t.ID] = t.Name
	}
	shape := map[uint64]string{}
	for _, s := range f.Services {
		for _, me := range s.Methods {
			shape[me.ID] = me.Shape()
		}
	}
	retired := map[schema.Space][]uint64{}
	if f.Def != nil {
		for _, r := range f.Def.Retired {
			retired[r.Space] = append(retired[r.Space], r.ID)
			out.Retired = append(out.Retired, jsonRetired{r.Space.String(), r.ID})
		}
	}
	for _, s := range services {
		js := jsonService{ID: s.ID, Name: s.Name, Methods: []jsonMethod{}}
		for _, me := range s.Methods {
			jm := jsonMethod{ID: me.ID, Name: me.Name, Shape: shape[me.ID], Input: refString(me.Input, names), Output: refString(me.Output, names), Errors: me.Errors}
			if jm.Errors == nil {
				jm.Errors = []uint64{}
			}
			jm.Flags = flagNames(me.Flags)
			js.Methods = append(js.Methods, jm)
		}
		out.Services = append(out.Services, js)
	}
	for _, t := range types {
		jt := jsonType{ID: t.ID, Kind: t.Kind.String(), Name: t.Name, Sparse: t.Flags&schema.StructSparse != 0, Values: t.Values}
		if t.Kind == schema.KindAlias {
			jt.Target = refString(t.Target, names)
		}
		for _, x := range t.Fields {
			jt.Fields = append(jt.Fields, jsonField{Tag: x.Tag, Name: x.Name, Type: refString(x.Type, names), Optional: x.Optional(), Deprecated: x.Flags&schema.FieldDeprecated != 0, Removed: x.Removed()})
		}
		out.Types = append(out.Types, jt)
	}
	for _, s := range sigils {
		k := "enum value"
		switch s.Kind {
		case schema.SigilError:
			k = "error"
		case schema.SigilSymbol:
			k = "symbol"
		case schema.SigilEnumValue:
		}
		out.Sigils = append(out.Sigils, jsonSigil{s.ID, s.Name, k})
	}
	return out
}

// defs are the built definitions of a facet or an interface.
func (f *SparrowFacet) defs() ([]schema.TypeDef, []schema.Service, []schema.Sigil) {
	if f.Def != nil {
		return f.Def.Types, f.Def.Services, f.Def.Sigils
	}
	if f.IfaceDef != nil {
		return f.IfaceDef.Types, f.IfaceDef.Services, f.IfaceDef.Sigils
	}
	return nil, nil, nil
}

// jsonIndent writes a value as indented JSON, list<T> left as written.
func jsonIndent(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(v)
	return b.Bytes(), err
}

// SparrowFiles writes each facet as its canonical CBOR, <facet>.sparrow,
// beside its readable form with its hash, each interface as
// <interface>.interface.sparrow and .interface.json, and the schema of
// every facet as schema.sparrow and schema.json.
func (m *Model) SparrowFiles() ([]File, error) {
	var out []File
	for _, f := range m.Interfaces {
		if f.IfaceDef == nil {
			return nil, fmt.Errorf("interface %s isn't valid", f.Name)
		}
		b, err := f.IfaceDef.CanonicalBytes()
		if err != nil {
			return nil, err
		}
		j, err := jsonIndent(f.readable())
		if err != nil {
			return nil, err
		}
		out = append(out, File{Path: f.Name + ".interface.sparrow", Content: b}, File{Path: f.Name + ".interface.json", Content: j})
	}
	s := m.SparrowSchema()
	if s == nil {
		return out, nil
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("the Sparrow schema isn't valid: %w", err)
	}
	for _, f := range m.Facets {
		b, err := f.Def.CanonicalBytes()
		if err != nil {
			return nil, err
		}
		j, err := jsonIndent(f.readable())
		if err != nil {
			return nil, err
		}
		out = append(out, File{Path: f.Name + ".sparrow", Content: b}, File{Path: f.Name + ".json", Content: j})
	}
	b, err := s.CanonicalBytes()
	if err != nil {
		return nil, err
	}
	h, err := s.Hash()
	if err != nil {
		return nil, err
	}
	out = append(out, File{Path: "schema.sparrow", Content: b})
	type facetEntry struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
		Hash string `json:"hash"`
		File string `json:"file"`
	}
	doc := struct {
		Format  uint64       `json:"format"`
		Name    string       `json:"name"`
		Version string       `json:"version"`
		Hash    string       `json:"hash"`
		Facets  []facetEntry `json:"facets"`
	}{s.Format, s.Name, s.Version, hex.EncodeToString(h), nil}
	for _, f := range m.Facets {
		doc.Facets = append(doc.Facets, facetEntry{f.ID, f.Name, f.HashHex(), f.Name + ".sparrow"})
	}
	j, err := jsonIndent(doc)
	if err != nil {
		return nil, err
	}
	out = append(out, File{Path: "schema.json", Content: j})
	return out, nil
}

// SparrowLockFor is the tree's sparrow.lock as generating would write it:
// every facet's entry kept while its version is the one recorded, and the
// facet's current form where the lock has none or an older version. Nil
// when the tree has no valid facet.
func (m *Model) SparrowLockFor() ([]byte, error) {
	l := &SparrowLock{Comment: lockComment}
	if m.lock != nil {
		l.Facets = append(l.Facets, m.lock.Facets...)
	}
	any := false
	for _, f := range m.Facets {
		if f.Def == nil {
			continue
		}
		any = true
		cur := f.readable()
		cur.ID = 0
		if old := l.facet(f.Name); old != nil {
			if old.Version == f.Version {
				continue
			}
			*old = *cur
			continue
		}
		l.Facets = append(l.Facets, cur)
	}
	if !any {
		return nil, nil
	}
	sort.SliceStable(l.Facets, func(i, j int) bool { return l.Facets[i].Name < l.Facets[j].Name })
	return jsonIndent(l)
}

// releaseLints compares a facet with its released version: a field the
// released version has that the facet dropped without a tombstone, a
// method of it that moved or was dropped without removed(…), and a type
// or sigil whose id changed. A new major version may break all of that.
func (m *Model) releaseLints(f *SparrowFacet) {
	rel := f.Released
	if rel == nil || f.Def == nil || schema.Major(rel.Version) != schema.Major(f.Version) {
		return
	}
	cur := f.readable()
	v := rel.Version
	curTypes := map[string]jsonType{}
	for _, t := range cur.Types {
		curTypes[t.Name] = t
	}
	for _, rt := range rel.Types {
		ct, ok := curTypes[rt.Name]
		if !ok {
			continue
		}
		at := m.typeSite(f, rt.Name)
		if rt.ID != ct.ID {
			m.releaseLint(f, at, "%s had TypeId %d in the released %s and has %d now, so peers of %s would misread it: keep the order types are declared in, or list it in a removed(…)", rt.Name, rt.ID, v, ct.ID, v)
		}
		fields := map[string]jsonField{}
		for _, x := range ct.Fields {
			fields[x.Name] = x
		}
		prev := ""
		for _, rf := range rt.Fields {
			cf, ok := fields[rf.Name]
			switch {
			case !ok:
				m.releaseLint(f, at, "%s lost %s, a field of the released %s, without a tombstone, so the fields after it would move: keep its slot with removed(%s: …, after = %s) in %s = %s { … }", rt.Name, rf.Name, v, rf.Name, prev, rt.Name, rt.Kind)
			case cf.Tag != rf.Tag:
				m.releaseLint(f, at, "%s of %s moved from tag %d in the released %s to %d, so peers of %s would misread it", rf.Name, rt.Name, rf.Tag, v, cf.Tag, v)
			default:
				prev = rf.Name
				continue
			}
			break
		}
	}
	curMethods := map[string]jsonMethod{}
	retired := map[uint64]bool{}
	for _, s := range cur.Services {
		for _, me := range s.Methods {
			curMethods[s.Name+"."+me.Name] = me
		}
	}
	if f.Def != nil {
		for _, r := range f.Def.Retired {
			if r.Space == schema.SpaceMethod {
				retired[r.ID] = true
			}
		}
	}
	for _, rs := range rel.Services {
		for _, rm := range rs.Methods {
			cm, ok := curMethods[rs.Name+"."+rm.Name]
			at := m.methodSite(f, rs.Name, rm.Name)
			switch {
			case !ok && !retired[rm.ID]:
				m.releaseLint(f, at, "%s lost %s, a method of the released %s, without removed(%s), so the methods after it would move", rs.Name, rm.Name, v, rm.Name)
			case ok && cm.ID != rm.ID:
				m.releaseLint(f, at, "the method order of %s changed against the released %s, so method ids would shift: %s was method %d and is %d now", rs.Name, v, rm.Name, rm.ID, cm.ID)
			default:
				continue
			}
			break
		}
	}
	curSigils := map[string]uint64{}
	for _, s := range cur.Sigils {
		curSigils[s.Name] = s.ID
	}
	for _, rs := range rel.Sigils {
		if id, ok := curSigils[rs.Name]; ok && id != rs.ID {
			m.releaseLint(f, f.node.Decl, "sigil %s was %d in the released %s and is %d now, so peers of %s would misread it", rs.Name, rs.ID, v, id, v)
		}
	}
}

func (m *Model) releaseLint(f *SparrowFacet, s resolve.Site, format string, args ...any) {
	m.Lints = append(m.Lints, Finding{Node: f.node, Site: s, Message: fmt.Sprintf(format, args...), Lint: "sparrow-release"})
}

// typeSite is where to report about a type of a facet: its entry, or the
// facet.
func (m *Model) typeSite(f *SparrowFacet, name string) resolve.Site {
	for _, ch := range f.node.Children {
		if ch.Shape == resolve.ShapeSet && ch.Name == name {
			return ch.Decl
		}
	}
	return f.node.Decl
}

// methodSite is where to report about a method: its entry, its service
// block, or the facet.
func (m *Model) methodSite(f *SparrowFacet, svc, method string) resolve.Site {
	for _, s := range f.Services {
		if s.Name != svc {
			continue
		}
		for _, me := range s.Methods {
			if me.Name == method && me.entry != nil && me.entry.Site.N != nil {
				return me.entry.Site
			}
		}
		if s.Binding != nil {
			return s.Binding.Node.Decl
		}
	}
	return f.node.Decl
}
