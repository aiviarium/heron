package check

import (
	"context"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/eval"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// expandMacros expands the invocations among invs that call a macro, for
// the resolver to add to the bodies that invoke them, and names the
// fragment of each that calls one, for the resolver to add its body.
// Expansion is evaluation: the machine has no processes, files,
// environment or clock, so nothing a macro does reaches outside the tree.
// An invocation in a body its fragment's or macro's `on` doesn't list, or
// of a macro without what it expects, isn't expanded: the checker reports
// it at the invocation.
func expandMacros(t *resolve.Tree, invs []*resolve.Node) []resolve.Expanded {
	c := types.New(t)
	var m *eval.Machine
	var out []resolve.Expanded
	for _, inv := range invs {
		d := c.Invoked(inv)
		if d == nil || !c.Placed(inv, d) {
			continue
		}
		if c.IsFragment(d) {
			out = append(out, resolve.Expanded{Inv: inv, Fragment: d})
			continue
		}
		if c.Lacks(inv, d) != "" {
			continue
		}
		if m == nil {
			m = eval.New(t, c, nil, eval.Caps{})
		}
		src, err := m.ExpandAt(context.Background(), d, inv.Decl, ast.Invoke{N: inv.Decl.N}.Args())
		out = append(out, resolve.Expanded{Inv: inv, Macro: d, Src: src, Err: err})
	}
	return out
}
