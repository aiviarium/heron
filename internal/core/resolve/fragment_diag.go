package resolve

import (
	"strings"

	"github.com/aiviarium/heron/internal/core/diag"
)

// Use returns the invocation of a fragment whose members the site was read
// for, or nil for a site of the tree's own.
func (s Site) Use() *FragmentUse {
	for sc := s.Scope; sc != nil; sc = sc.Parent {
		if sc.Use != nil {
			return sc.Use
		}
	}
	return nil
}

// SiteDiag makes a diagnostic about a site: at the site, or, for a site an
// invocation of a fragment added, at the invocation, through every level
// of invocation, with the place in the fragment as related information.
func SiteDiag(sev diag.Severity, s Site, code, msg string) diag.Diagnostic {
	start, end := s.Span()
	file := ""
	if s.File != nil {
		file = string(s.File.ID)
	}
	d := diag.Diagnostic{File: file, Start: start, End: end, Severity: sev, Code: code, Message: msg}
	return MapUse(d, s)
}

// MapUse moves a diagnostic about a site an invocation of a fragment added
// to the invocation, through every level of invocation.
func MapUse(d diag.Diagnostic, s Site) diag.Diagnostic {
	for i := 0; i < 64; i++ {
		u := s.Use()
		if u == nil {
			break
		}
		d = AtInvocation(d, u.Inv, u.Fragment)
		s = u.Inv.Decl
	}
	return d
}

// FragmentPlace returns where in a fragment a diagnostic moved to an
// invocation arose, the innermost place when invocations nest, and whether
// it was moved at all.
func FragmentPlace(d diag.Diagnostic) (diag.Related, bool) {
	var out diag.Related
	found := false
	for _, r := range d.Related {
		if strings.HasPrefix(r.Message, "in fragment ") {
			out, found = r, true
		}
	}
	return out, found
}

// DropDeclared drops each diagnostic moved to an invocation that its
// fragment's declaration reports too, at the same place: the declaration's
// problem, reported there once.
func DropDeclared(ds diag.List) diag.List {
	type key struct {
		file       string
		start, end int
		code       string
	}
	at := map[key]bool{}
	for _, d := range ds {
		if _, moved := FragmentPlace(d); !moved {
			at[key{d.File, d.Start, d.End, d.Code}] = true
		}
	}
	out := ds[:0]
	for _, d := range ds {
		if r, moved := FragmentPlace(d); moved && at[key{r.File, r.Start, r.End, d.Code}] {
			continue
		}
		out = append(out, d)
	}
	return out
}

// WalkDecls calls f for every node of the tree in document order, as Walk
// does, and for the members of each fragment's body as read where it's
// declared, after the fragment.
func (t *Tree) WalkDecls(f func(*Node)) {
	var walk func(*Node)
	walk = func(n *Node) {
		f(n)
		for _, c := range n.Children {
			walk(c)
		}
		if n.Fragment != nil && n.Fragment.Body != nil {
			walk(n.Fragment.Body)
		}
	}
	walk(t.Root)
}

// Invoked reports whether a node is, or is in, a node an invocation of a
// fragment added.
func (n *Node) Invoked() bool {
	for x := n; x != nil; x = x.Parent {
		if x.Use != nil {
			return true
		}
	}
	return false
}
