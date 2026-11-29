package docs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/eval"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// Change is one node that differs between two versions of a tree, as
// std/site' Change.
type Change struct {
	Change string `json:"change"` // "added", "removed" or "changed"
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
}

// Changes compares two checked trees by node path: the nodes only the new
// one has, those only the old one has, and those whose own text differs,
// their declaration less what their children declare, and their prose.
// Only named nodes of a kind are compared, not the standard packages'.
func Changes(old, new *check.Result) []Change {
	before, after := signatures(old), signatures(new)
	var out []Change
	for p, a := range after {
		b, ok := before[p]
		switch {
		case !ok:
			out = append(out, Change{Change: "added", Path: p, Kind: a.kind, Title: a.title})
		case b.text != a.text || b.kind != a.kind:
			out = append(out, Change{Change: "changed", Path: p, Kind: a.kind, Title: a.title})
		}
	}
	for p, b := range before {
		if _, ok := after[p]; !ok {
			out = append(out, Change{Change: "removed", Path: p, Kind: b.kind, Title: b.title})
		}
	}
	order := map[string]int{"added": 0, "changed": 1, "removed": 2}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Change != out[j].Change {
			return order[out[i].Change] < order[out[j].Change]
		}
		return out[i].Path < out[j].Path
	})
	return out
}

type signature struct{ kind, title, text string }

func signatures(res *check.Result) map[string]signature {
	s := New(res.Tree, res.Checker, Options{})
	tracked := func(n *resolve.Node) bool {
		return n.Name != "" && n.Shape != resolve.ShapeSet && n.Shape != resolve.ShapeValue &&
			s.own(n) && s.kindPath(n) != "" && n != s.Config.Node
	}
	out := map[string]signature{}
	s.walk(func(n *resolve.Node) {
		if !tracked(n) || n.Decl.N == nil {
			return
		}
		text := n.Decl.N.Text()
		start, _ := n.Decl.N.Span()
		// Cut what the children declare, from the end so offsets hold.
		var cuts [][2]int
		for _, c := range n.Children {
			if !tracked(c) || c.Decl.N == nil || c.Decl.File != n.Decl.File {
				continue
			}
			cs, ce := c.Decl.N.Span()
			if cs >= start && ce-start <= len(text) && cs-start >= 0 {
				cuts = append(cuts, [2]int{cs - start, ce - start})
			}
		}
		sort.Slice(cuts, func(i, j int) bool { return cuts[i][0] > cuts[j][0] })
		for _, c := range cuts {
			text = text[:c[0]] + text[c[1]:]
		}
		var b strings.Builder
		b.WriteString(strings.Join(strings.Fields(text), " "))
		for _, p := range n.Prose {
			if p.N == nil || p.File == n.Decl.File {
				continue // prose in the declaration is already in its text
			}
			b.WriteString("\n")
			b.WriteString(strings.Join(strings.Fields(p.N.Text()), " "))
		}
		out[n.Path()] = signature{kind: s.kindPath(n), title: displayName(s, n), text: b.String()}
	})
	return out
}

// registerChanges backs std/site' changes(from, to): the changes between
// the trees at two entry points, each a file or a folder's index.heron, a
// relative one from the project's root, read with the run's permissions.
func registerChanges(r *registry.Registry) {
	r.MustAddFunc(registry.Func{Name: "site.changes", Summary: "the changes between two versions of a tree", Call: func(ctx context.Context, c *registry.FuncCall) (any, error) {
		m := eval.MachineOf(ctx)
		if m == nil {
			return nil, fmt.Errorf("site.changes: called outside a run")
		}
		load := func(arg string) (*check.Result, error) {
			p, _ := c.Args[arg].(string)
			if p == "" {
				p = "."
			}
			if !filepath.IsAbs(p) {
				p = filepath.Join(m.Dir, p)
			}
			if m.Permit != nil {
				if err := m.Permit.Allow(eval.AccessRead, p); err != nil {
					return nil, &registry.Thrown{Type: "ChangesError", Fields: map[string]any{"message": err.Error(), "path": p}}
				}
			}
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				p = filepath.Join(p, "index.heron")
			}
			id, err := resolve.Canonical(p)
			if err != nil {
				return nil, &registry.Thrown{Type: "ChangesError", Fields: map[string]any{"message": err.Error(), "path": p}}
			}
			res := check.NewSession().Check(id)
			if res.Diags.HasErrors() {
				for _, d := range res.Diags {
					return nil, &registry.Thrown{Type: "ChangesError", Fields: map[string]any{"message": "doesn't check: " + d.Message, "path": p}}
				}
			}
			return res, nil
		}
		from, err := load("from")
		if err != nil {
			return nil, err
		}
		to, err := load("to")
		if err != nil {
			return nil, err
		}
		var out []any
		for _, ch := range Changes(from, to) {
			out = append(out, map[string]any{"change": ch.Change, "path": ch.Path, "kind": ch.Kind, "title": ch.Title})
		}
		if out == nil {
			out = []any{}
		}
		return out, nil
	}})
}
