package lint

import (
	"fmt"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// macroAsFragment suggests a fragment for a macro whose template inserts
// nothing but whole arguments: each insert a parameter by itself, standing
// where a name, a value or a reference does, never part of a name or a
// string. Such a template is almost static tree, which a fragment says as
// tree, checked where it's declared.
func macroAsFragment(in *Input) {
	c := in.Checker
	eachNode(in, func(n *resolve.Node) {
		if !c.IsMacro(n) || len(n.Code) > 0 {
			return
		}
		var tmpl *syntax.Node
		var src string
		switch {
		case n.Source != nil && n.Source.Template != nil:
			tmpl, src = n.Source.Template, n.Source.Src
		case n.Value != nil && n.ValueSite.File != nil:
			n.Value.Syntax().Walk(func(x *syntax.Node) bool {
				if tmpl == nil && x.Kind == syntax.StringLit {
					tmpl = x
				}
				return tmpl == nil
			})
			src = n.ValueSite.File.Src
		}
		if tmpl == nil {
			return
		}
		params := map[string]bool{}
		for _, p := range c.Params(n) {
			params[p.Name] = true
		}
		whole := true
		tmpl.Walk(func(x *syntax.Node) bool {
			if !whole || x.Kind != syntax.Insert {
				return whole
			}
			if !wholeArgument(x, src, params) {
				whole = false
			}
			return false
		})
		if !whole {
			return
		}
		at := n.Decl
		if p := childSyntax(n.Decl.N, syntax.Path); p != nil {
			at = resolve.Site{File: n.Decl.File, N: p, Scope: n.Decl.Scope}
		}
		in.Report(n, at, diag.Warning, fmt.Sprintf("macro %s inserts only whole arguments: write it as a fragment, in a package body, whose body is checked where it's declared", n.Name))
	})
}

// wholeArgument reports whether an insert is a parameter by itself,
// standing apart from the text around it.
func wholeArgument(ins *syntax.Node, src string, params map[string]bool) bool {
	i := ast.Insert{N: ins}
	var path *syntax.Node
	if p := i.Path(); p.N != nil && i.Args().N == nil {
		path = p.N
	} else if pe, ok := i.Expr().(ast.PathExpr); ok && i.Path().N == nil {
		path = pe.Path().N
	}
	if path == nil {
		return false
	}
	segs := resolve.PathSegs(path)
	if len(segs) != 1 || !params[segs[0]] {
		return false
	}
	start, end := ins.Span()
	if start < 0 || end > len(src) {
		return false
	}
	before, after := byte(' '), byte(' ')
	if start > 0 {
		before = src[start-1]
	}
	if end < len(src) {
		after = src[end]
	}
	if before == '"' && after == '"' {
		// The whole of a string: a value an argument fills.
		return true
	}
	return !partOfWord(before) && !partOfWord(after)
}

// partOfWord reports whether a character joins an insert to a name, a
// number, a path or a string around it.
func partOfWord(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' || strings.IndexByte("_\"'`/.-", b) >= 0
}

func childSyntax(n *syntax.Node, k syntax.Kind) *syntax.Node {
	if n == nil {
		return nil
	}
	for _, ch := range n.Children {
		if ch, ok := ch.(*syntax.Node); ok && ch.Kind == k {
			return ch
		}
	}
	return nil
}
