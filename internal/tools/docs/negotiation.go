package docs

import (
	"strings"

	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// negotiationErrors are the errors std/http declares for a negotiated
// route: NotAcceptable (406) where its entries differ in what they
// produce, UnsupportedMediaType (415) where they differ in what they take.
func negotiationErrors(g *bind.NegotiatedRoute) []*resolve.Node {
	if g == nil || len(g.Routes) == 0 || g.Routes[0].Entry.Binding.Package == nil {
		return nil
	}
	pkg := g.Routes[0].Entry.Binding.Package
	var out []*resolve.Node
	if len(g.ResponseTypes()) > 1 {
		if n := pkg.Child("NotAcceptable"); n != nil {
			out = append(out, n)
		}
	}
	if g.RequestNegotiated() {
		if n := pkg.Child("UnsupportedMediaType"); n != nil {
			out = append(out, n)
		}
	}
	return out
}

// opGroup is the negotiated route a call is an entry of in its first HTTP
// binding, or nil.
func (s *Site) opGroup(op *resolve.Node) *bind.NegotiatedRoute {
	e := httpEntry(s, op)
	if e == nil {
		return nil
	}
	if g := bind.NegotiatedRouteOf(s.Checker, e); g != nil && g.Negotiated() {
		return g
	}
	return nil
}

// negotiationGrid writes a negotiated route as a grid of request media
// type by response media type, each cell linking to the call that answers
// it, the current call's marked, then the errors of the route: the union
// of its calls', and 406 and 415.
func (c *Ctx) negotiationGrid(g *bind.NegotiatedRoute, current *resolve.Node) {
	s := c.Site
	reqs, resps := g.RequestTypes(), g.ResponseTypes()
	c.W(`<div class="table-wrap"><table class="negotiation"><thead><tr><th scope="col">`, esc(label("docs.label.negotiation_corner")), `</th>`)
	for _, r := range resps {
		c.W(`<th scope="col"><code>`, esc(r), `</code></th>`)
	}
	c.W(`</tr></thead><tbody>`)
	for _, q := range reqs {
		c.W(`<tr><th scope="row">`)
		if q == "" {
			c.W(esc(label("docs.label.no_body")))
		} else {
			c.W(`<code>`, esc(q), `</code>`)
		}
		c.W(`</th>`)
		for _, r := range resps {
			rt := g.Cell(q, r)
			if rt == nil {
				c.W(`<td class="none">–</td>`)
				continue
			}
			call := rt.Entry.Call
			cls := ""
			if call == current {
				cls = ` class="current"`
			}
			c.W(`<td`, cls, `>`)
			c.Link(call, displayName(s, call))
			c.W(`</td>`)
		}
		c.W(`</tr>`)
	}
	c.W(`</tbody></table></div>`)
	// The route's errors: every call's, then the negotiation's own.
	var errs []string
	seen := map[*resolve.Node]bool{}
	add := func(t *resolve.Node) {
		if seen[t] || !s.Checker.IsError(t) {
			return
		}
		seen[t] = true
		st := s.Checker.ErrorStatus(t)
		html := `<code class="t">` + esc(t.Name) + `</code>`
		if st != "" {
			html = `<code class="status err">` + esc(st) + `</code> ` + html
		}
		errs = append(errs, html)
	}
	for _, r := range g.Routes {
		for _, holder := range []*resolve.Node{r.Entry.Call, r.Entry.Call.Parent} {
			for _, a := range annotationsNamed(holder, "throws") {
				for _, e := range argExprs(a.Args()) {
					if t := s.refTarget(e.Syntax(), holder.Decl); t != nil {
						add(t)
					}
				}
			}
		}
	}
	for _, t := range negotiationErrors(g) {
		add(t)
	}
	if len(errs) > 0 {
		c.W(`<p class="err-fields negotiation-errors"><span class="label">`, esc(label("docs.heading.errors")), `</span> `, strings.Join(errs, ", "), `</p>`)
	}
}
