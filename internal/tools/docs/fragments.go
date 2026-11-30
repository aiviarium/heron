package docs

import (
	"strings"

	"github.com/aiviarium/heron/internal/core/resolve"
)

// fragmentSignature is a fragment as it's invoked: its name and
// parameters, as `greeting(who: Ref(actor))`.
func fragmentSignature(f *resolve.Node) string {
	return signatureOf(f)
}

// schemaFragmentsList lists a package's fragments on the schema landing
// page: each with the kinds whose bodies it lands in.
func (c *Ctx) schemaFragmentsList(p *schemaPkg) {
	s := c.Site
	if len(p.fragments) == 0 {
		return
	}
	c.Heading(3, p.id+"--fragments", label("docs.schema.fragments"), "")
	var rows [][]string
	for _, f := range p.fragments {
		name := `<a class="ref" href="` + attr(s.schemaURL(f)) + `"><code>` + esc(fragmentSignature(f)) + `</code></a>`
		rows = append(rows, []string{name, s.schemaLinks2(s.Checker.On(f)), s.schemaSentence(f)})
	}
	c.schemaTable([]string{label("docs.schema.col_fragment"), label("docs.schema.lands_in"), label("docs.col.description")}, rows, nil)
}

// fragmentPage is a fragment's page of the schema reference: its
// declaration, the kinds it lands in, what it expects and its parameters.
func (s *Site) fragmentPage(c *Ctx) error {
	f := s.schema.pageOf[c.Page]
	if f == nil {
		return nil
	}
	c.W(`<section class="node fragment-page" id="`, attr(Anchor(f)), `">`)
	c.W(s.codeFrame("heron", s.declFile(f), s.highlightDecl(f.Decl, true), dedent(strings.TrimSpace(declText(f)), declIndent(f.Decl))))
	if h := s.schemaDoc(f); h != "" {
		c.W(`<div class="prose">`, h, `</div>`)
	}
	c.W(`<dl class="facts"><div class="fact"><dt>`, esc(label("docs.schema.lands_in")), `</dt><dd>`, s.schemaLinks2(s.Checker.On(f)), `</dd></div>`)
	if es := s.Checker.Expects(f); len(es) > 0 {
		var items []string
		for _, e := range es {
			items = append(items, `<code>`+esc(e.Name)+`: `+esc(strings.TrimSpace(e.Type.Syntax().Text()))+`</code>`)
		}
		c.W(`<div class="fact"><dt>`, esc(label("docs.schema.expects")), `</dt><dd>`, strings.Join(items, ", "), `</dd></div>`)
	}
	c.W(`</dl>`)
	if ps := s.paramsOf(f); len(ps) > 0 {
		c.Heading(2, Anchor(f)+".params", label("docs.schema.parameters"), "")
		c.paramsTable(ps)
	}
	c.W(`</section>`)
	return nil
}

// fromFragment is the note on a node an invocation of a fragment added:
// the node is the invoking body's own, and the note links the fragment it
// came from.
func (s *Site) fromFragment(n *resolve.Node) string {
	if n == nil || n.Use == nil {
		return ""
	}
	f := n.Use.Fragment
	name := `<code>` + esc(f.Name) + `</code>`
	if u := s.schemaURL(f); u != "" {
		name = `<a class="ref" href="` + attr(u) + `">` + name + `</a>`
	}
	text := esc(label("docs.schema.from_fragment", "fragment", "\x00"))
	return ` <span class="from-fragment">` + strings.Replace(text, "\x00", name, 1) + `</span>`
}
