package bind

import (
	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// Stmts reads the statements of any node's body: its anonymous children,
// as a format's cbor.deterministic().
func Stmts(c *types.Checker, n *resolve.Node) []*Stmt {
	var out []*Stmt
	for _, ch := range n.Children {
		if ch.Shape != resolve.ShapeAnon {
			continue
		}
		if s := readStmt(c, ch); s != nil {
			out = append(out, s)
		}
	}
	return out
}

// EncodingPackage is the package of an encoding statement: a call of a
// func without a result, declared by a package that declares an encoding,
// as cbor.deterministic() or json.keys(camel). It's nil for any other
// statement.
func EncodingPackage(c *types.Checker, s *Stmt) *resolve.Node {
	if !s.Func {
		return nil
	}
	d := c.Refs[ast.Invoke{N: s.Node.Decl.N}.Path().N]
	if d == nil || d.Parent == nil || project.KindArg(c, d, "returns") != nil {
		return nil
	}
	if Codec(c, d.Parent) == nil {
		return nil
	}
	return d.Parent
}

// Codec is the encoding a package declares, as cbor.codec, or nil.
func Codec(c *types.Checker, pkg *resolve.Node) *resolve.Node {
	if pkg == nil {
		return nil
	}
	for _, ch := range pkg.Children {
		if ch.Name != "" && project.KindPath(c, ch) == "apis.encoding" {
			return ch
		}
	}
	return nil
}

// IsFormat reports whether a node is a format, as `wire: format(…)`.
func IsFormat(c *types.Checker, n *resolve.Node) bool {
	return project.KindPath(c, n) == "apis.format"
}

// EncodingPackages are the names of the packages whose encodings a binding's
// bodies are written in: those its `encodings` or `encoding` argument
// names, or json where it names none.
func (b *Binding) EncodingPackages(c *types.Checker) []string {
	e := b.Args.Get(-1, "encodings")
	if e == nil {
		e = b.Args.Get(-1, "encoding")
	}
	if e == nil && b.Facet != nil {
		// A Sparrow service block is written in its facet's CBOR.
		return []string{"cbor"}
	}
	if e == nil {
		return []string{"json"}
	}
	var exprs []ast.Expr
	if a, ok := e.(ast.ArrayExpr); ok {
		exprs = a.Exprs()
	} else {
		exprs = []ast.Expr{e}
	}
	var out []string
	for _, x := range exprs {
		if t := project.RefTarget(c, x.Syntax(), b.Args.SiteOf(x)); t != nil && t.Parent != nil {
			out = append(out, t.Parent.Name)
		}
	}
	return out
}
