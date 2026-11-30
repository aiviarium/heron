// Package jsonnames reads std/json's statements in a binding or a format:
// `json.keys(camel)`, the case every name it writes is in, and
// `json.key(Note.updated_at, "updatedAt")`, one member's or parameter's
// name. The JSON-RPC projection and the docs read names through it; a value
// written outside a binding or format, as json.encode writes one, keeps its
// members' names as written.
package jsonnames

import (
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// Camel is the case that writes line_number as lineNumber.
const Camel = "camel"

// Names are the names a binding or format writes in JSON: Case for every
// name, "camel" or "", and Keys for single members and parameters, by
// the syntax that declares them.
type Names struct {
	Case string
	Keys map[*syntax.Node]string
}

// Read reads the json statements among a body's statements.
func Read(stmts []*bind.Stmt) Names {
	var n Names
	for _, s := range stmts {
		if !s.Func || s.Pkg != "json" {
			continue
		}
		switch s.Kind {
		case "keys":
			if bind.Variant(s.Args.Get(0, "case")) == Camel {
				n.Case = Camel
			}
		case "key":
			if s.Target == nil || s.Target.Decl.N == nil {
				continue
			}
			if v := s.Rest.String(0, "name"); v != "" {
				if n.Keys == nil {
					n.Keys = map[*syntax.Node]string{}
				}
				n.Keys[s.Target.Decl.N] = v
			}
		}
	}
	return n
}

// Member is a member's name in JSON.
func (n Names) Member(member *resolve.Node) string {
	if member == nil {
		return ""
	}
	if v, ok := n.Keys[member.Decl.N]; ok && member.Decl.N != nil {
		return v
	}
	return Apply(member.Name, n.Case)
}

// Param is a parameter's name in JSON.
func (n Names) Param(p ast.Param) string {
	if v, ok := n.Keys[p.N]; ok && p.N != nil {
		return v
	}
	name := ""
	if p.Ident() != nil {
		name = p.Ident().Text
	}
	return Apply(name, n.Case)
}

// Apply writes a name in a case.
func Apply(name, c string) string {
	if c != Camel {
		return name
	}
	var b strings.Builder
	up := false
	for _, r := range name {
		switch {
		case r == '_':
			up = true
		case up:
			b.WriteString(strings.ToUpper(string(r)))
			up = false
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
