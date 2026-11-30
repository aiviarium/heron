package lsp

import (
	"encoding/json"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// directiveDecl is the declaration of a directive, `import` or `include`,
// in std/schema: the loader knows the directives without it, and it's
// there for hover, completion and signature help.
func (s *Session) directiveDecl(name string) *resolve.Node {
	p, _ := s.chk.Resolver.Package("std/schema@1")
	if p == nil || p.Node == nil {
		return nil
	}
	return p.Node.Child(name)
}

// directiveAt returns the directive call whose path ident is tok, or nil.
func directiveAt(tok *syntax.Token, anc []*syntax.Node) *syntax.Node {
	if tok == nil || tok.Kind != syntax.Ident || len(anc) < 2 || anc[0].Kind != syntax.Path || anc[1].Kind != syntax.Invoke {
		return nil
	}
	if resolve.DirectiveName(ast.Invoke{N: anc[1]}) == "" {
		return nil
	}
	return anc[1]
}

type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter int                    `json:"activeParameter"`
}

type SignatureInformation struct {
	Label         string                 `json:"label"`
	Documentation *MarkupContent         `json:"documentation,omitempty"`
	Parameters    []ParameterInformation `json:"parameters"`
}

type ParameterInformation struct {
	Label string `json:"label"`
}

// signatureHelp answers inside the arguments of a directive call: its
// signature from std/schema, with the entries or `as` active.
func (s *Session) signatureHelp(params json.RawMessage) (any, error) {
	var p TextDocumentPositionParams
	id, off, err := s.position(params, &p)
	if err != nil {
		return nil, err
	}
	f := s.file(id)
	if f == nil {
		return nil, nil
	}
	_, anc := tokenContaining(f.Tree.Root, max(off-1, 0))
	for i, a := range anc {
		if a.Kind != syntax.Args || i+1 >= len(anc) || anc[i+1].Kind != syntax.Invoke {
			continue
		}
		name := resolve.DirectiveName(ast.Invoke{N: anc[i+1]})
		if name == "" {
			return nil, nil
		}
		if st, _ := a.Span(); off <= st {
			return nil, nil
		}
		d := s.directiveDecl(name)
		if d == nil {
			return nil, nil
		}
		sig := SignatureInformation{Label: strings.Join(strings.Fields(signature(d)), " ")}
		if doc := docText(d); doc != "" {
			sig.Documentation = &MarkupContent{Kind: "markdown", Value: doc}
		}
		for _, x := range (ast.Declare{N: d.Decl.N}).Params().Params() {
			sig.Parameters = append(sig.Parameters, ParameterInformation{Label: strings.TrimSpace(x.N.Text())})
		}
		active := 0
		for _, x := range anc[:i] {
			if x.Kind == syntax.NamedArg {
				if id := (ast.NamedArg{N: x}).Ident(); id != nil {
					for k, pr := range (ast.Declare{N: d.Decl.N}).Params().Params() {
						if pi := pr.Ident(); pi != nil && pi.Text == id.Text {
							active = k
						}
					}
				}
			}
		}
		return SignatureHelp{Signatures: []SignatureInformation{sig}, ActiveParameter: active}, nil
	}
	return nil, nil
}
