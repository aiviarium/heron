package sparrowschema

import (
	"bytes"
	"sort"
)

// State is a peer's schema as one session tracks it: the canonical
// schema, its epoch, and the last version of each facet removed during the
// session, since a removed facet id comes back only as a compatible
// successor with the same name and major version (core 6.1). Apply
// returns a new State.
type State struct {
	schema  *Schema
	epoch   uint64
	removed map[uint64]*Facet
}

// NewState starts tracking a received schema at epoch 0.
func NewState(s *Schema) (*State, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &State{schema: s.Canonical(), removed: map[uint64]*Facet{}}, nil
}

// Schema returns a copy of the current canonical schema.
func (st *State) Schema() *Schema { return st.schema.Clone() }

// Epoch returns the current epoch.
func (st *State) Epoch() uint64 { return st.epoch }

// Hash returns the current schema hash.
func (st *State) Hash() ([]byte, error) { return st.schema.Hash() }

// RemovedFacetIDs returns, sorted, the ids of the facets removed during
// the session and not added back.
func (st *State) RemovedFacetIDs() []uint64 { return sortedKeys(st.removed) }

// Apply applies a delta and returns the state at the next epoch. It checks
// each replacement for compatibility (core 6.6 rule 2), the rule for
// removed facet ids (6.1), and then the whole schema (6.6 rule 3).
func (st *State) Apply(d Delta) (*State, error) {
	n := &State{schema: st.schema.Clone(), epoch: st.epoch + 1, removed: map[uint64]*Facet{}}
	for k, v := range st.removed {
		n.removed[k] = v
	}
	s := n.schema
	for _, op := range d {
		switch op.Op {
		case OpPut:
			if op.Facet == nil {
				return nil, errorf(CodeMalformed, "a put without a facet")
			}
			f := op.Facet.Canonical()
			if cur := s.Facet(f.ID); cur != nil {
				if err := Compatible(cur, f); err != nil {
					return nil, err
				}
				*cur = *f
				continue
			}
			if last, ok := n.removed[f.ID]; ok {
				if last.Name != f.Name || Major(last.Version) != Major(f.Version) {
					return nil, errorf(CodeRemovedFacetMismatch,
						"facet %d was %q %s; it comes back only with the same name and major version, not as %q %s",
						f.ID, last.Name, last.Version, f.Name, f.Version)
				}
				if err := Compatible(last, f); err != nil {
					return nil, err
				}
				delete(n.removed, f.ID)
			}
			s.Facets = append(s.Facets, *f)
		case OpRemove:
			i := -1
			for j := range s.Facets {
				if s.Facets[j].ID == op.FacetID {
					i = j
				}
			}
			if i < 0 {
				return nil, errorf(CodeUnknownFacet, "facet %d isn't in the schema", op.FacetID)
			}
			gone := s.Facets[i]
			n.removed[op.FacetID] = &gone
			s.Facets = append(s.Facets[:i:i], s.Facets[i+1:]...)
		case OpAnnotations:
			s.Annotations = op.Annotations.clone()
		case OpVersion:
			s.Version = op.Version
		default:
			return nil, errorf(CodeUnknownDeltaOp, "delta op %d", op.Op)
		}
	}
	sort.SliceStable(s.Facets, func(i, j int) bool { return s.Facets[i].ID < s.Facets[j].ID })
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return n, nil
}

// ApplyUpdate applies a SchemaUpdate: its epoch is the next one, and the
// schema hash after the delta is hash.
func (st *State) ApplyUpdate(epoch uint64, hash []byte, d Delta) (*State, error) {
	if epoch != st.epoch+1 {
		return nil, errorf(CodeEpochMismatch, "epoch %d after %d", epoch, st.epoch)
	}
	n, err := st.Apply(d)
	if err != nil {
		return nil, err
	}
	h, err := n.Hash()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(h, hash) {
		return nil, errorf(CodeHashMismatch, "schema hash %x, the update names %x", h, hash)
	}
	return n, nil
}
