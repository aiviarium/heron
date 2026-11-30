package docs

import (
	"strings"

	"github.com/aiviarium/heron/internal/core/project"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/rpc"
	"github.com/aiviarium/heron/internal/core/syntax"
)

// formatModel is the tree's formats, read on first use.
func (s *Site) formatModel() *rpc.FormatSet {
	if s.formatSet == nil {
		s.formatSet = rpc.Formats(s.contractTree(), s.Checker)
	}
	return s.formatSet
}

// renderFormat writes a format's page: its declaration, prose, encoding,
// roots and statements, its CDDL, and the types its body declares.
func renderFormat(c *Ctx) error {
	n := c.Node
	s := c.Site
	f := s.formatModel().FormatOf(n)
	c.W(`<section class="node format-page" id="`, attr(Anchor(n)), `">`)
	c.title("")
	c.Prose(n)
	var facts []string
	if f != nil && f.Codec != nil {
		facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.encoding"))+`</dt><dd><code>`+esc(f.Encoding+"."+f.Codec.Name)+`</code></dd></div>`)
	}
	if f != nil && len(f.Roots) > 0 {
		var ls []string
		for _, r := range f.Roots {
			text := r.Text
			if r.Decl != nil {
				ls = append(ls, s.linkHTML(r.Decl, `<code>`+esc(text)+`</code>`, ""))
				continue
			}
			ls = append(ls, `<code>`+esc(text)+`</code>`)
		}
		facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.roots"))+`</dt><dd>`+strings.Join(ls, ", ")+`</dd></div>`)
	}
	if f != nil {
		var ss []string
		for _, st := range f.Stmts {
			if st.Func {
				ss = append(ss, `<code>`+esc(strings.Join(strings.Fields(st.Node.Decl.N.Text()), " "))+`</code>`)
			}
		}
		if len(ss) > 0 {
			facts = append(facts, `<div class="fact"><dt>`+esc(label("docs.label.statements"))+`</dt><dd>`+strings.Join(ss, ", ")+`</dd></div>`)
		}
	}
	if len(facts) > 0 {
		c.W(`<dl class="facts">`, strings.Join(facts, ""), `</dl>`)
	}
	if f != nil && len(f.Rules) > 0 {
		c.Heading(c.Level+1, Anchor(n)+".cddl", label("docs.heading.cddl"), "")
		cddl := f.CDDL()
		c.W(s.codeFrame("cddl", f.Name+".cddl", esc(cddl), cddl))
	}
	var owned []string
	for _, ch := range n.Children {
		if ch.Name != "" && (s.Checker.IsType(ch) || ch.Shape == resolve.ShapeSet) {
			owned = append(owned, `<li>`+s.linkHTML(ch, `<code>`+esc(ch.Name)+`</code>`, "")+`</li>`)
		}
	}
	if len(owned) > 0 {
		c.Heading(c.Level+1, Anchor(n)+".types", label("docs.heading.format_types"), "")
		c.W(`<ul>`, strings.Join(owned, ""), `</ul>`)
	}
	c.W(`</section>`)
	return nil
}

// formatsOfCall are the formats that write a call's result: those whose
// roots or rules include a type its result names.
func (s *Site) formatsOfCall(call *resolve.Node) []*rpc.Format {
	e := project.KindArg(s.Checker, call, "returns")
	if e == nil {
		return nil
	}
	var out []*rpc.Format
	seen := map[*rpc.Format]bool{}
	e.Syntax().Walk(func(x *syntax.Node) bool {
		if x.Kind != syntax.Path {
			return true
		}
		d := project.RefTarget(s.Checker, x, call.Decl)
		if d == nil {
			return false
		}
		fs := s.formatModel().Reaching(d)
		if o := s.formatModel().Owner(d); o != nil {
			fs = append(fs, o)
		}
		for _, f := range fs {
			if !seen[f] {
				seen[f] = true
				out = append(out, f)
			}
		}
		return false
	})
	return out
}
