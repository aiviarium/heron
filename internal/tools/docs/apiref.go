package docs

import (
	"sort"
	"strings"

	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/rpc"
)

// apiReference builds the API reference's groups: each service with its
// calls, then in groups that open the types only it reaches and the errors
// only its calls throw; the types more than one service reaches, or none,
// under Types, and such errors under Errors; each format with the types its
// body declares; and the bindings.
func (s *Site) apiReference(ref *Area) []NavGroup {
	page := func(n *resolve.Node, title, layout string) *Page {
		if p := s.pageOf[n]; p != nil {
			return p
		}
		p := &Page{Node: n, File: s.fileFor(n), Title: title, Layout: layout, Area: ref}
		s.add(p)
		return p
	}
	typePages := func(ns []*resolve.Node) []*Page {
		sorted := append([]*resolve.Node(nil), ns...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
		var out []*Page
		for _, t := range sorted {
			layout := "type"
			if s.isAlias(t) {
				layout = "alias"
			}
			out = append(out, page(t, t.Name, layout))
		}
		return out
	}

	// Each service with its calls.
	var apiGroups []NavGroup
	for _, a := range s.apis {
		p := page(a, displayName(s, a), "api")
		g := NavGroup{Title: p.Title, Head: p, Pages: []*Page{p}}
		for _, op := range a.Children {
			if s.kindPath(op) != "types.op" {
				continue
			}
			m, _ := httpRoute(s, op)
			if m == "" && wsRoute(s, op) != "" {
				m = "WS"
			}
			if m == "" {
				m = s.navMethod(op)
			}
			q := &Page{Node: op, File: s.fileFor(op), Title: displayName(s, op), Layout: "op", Area: ref, Parent: p, Method: m, BindMethods: s.bindMethods(op, m)}
			s.add(q)
			p.Children = append(p.Children, q)
			g.Pages = append(g.Pages, q)
		}
		apiGroups = append(apiGroups, g)
	}

	// Who reaches what: the services whose calls name a type or throw an
	// error, directly or through the fields of other types.
	listed := map[*resolve.Node]bool{}
	for _, t := range s.types {
		listed[t] = true
	}
	for _, e := range s.errors {
		listed[e] = true
	}
	reachers := map[*resolve.Node][]*resolve.Node{}
	for _, a := range s.apis {
		for _, t := range s.apiTypes(a) {
			if listed[t] {
				reachers[t] = appendOnce(reachers[t], a)
			}
		}
	}
	isFormat := map[*resolve.Node]bool{}
	for _, f := range s.formats {
		isFormat[f] = true
	}
	formatOf := func(t *resolve.Node) *resolve.Node {
		if len(s.formats) == 0 {
			return nil
		}
		if f := s.formatModel().Owner(t); f != nil && isFormat[f.Node] {
			return f.Node
		}
		return nil
	}
	lastAPI := map[*resolve.Node]*resolve.Node{}
	for _, a := range s.apis {
		lastAPI[a.Parent] = a
	}
	ownTypes := map[*resolve.Node][]*resolve.Node{}
	ownErrors := map[*resolve.Node][]*resolve.Node{}
	byFormat := map[*resolve.Node][]*resolve.Node{}
	extra := map[*resolve.Node][]*resolve.Node{}
	var shared, rest, errs []*resolve.Node
	for _, t := range s.types {
		if f := formatOf(t); f != nil {
			byFormat[f] = append(byFormat[f], t)
			continue
		}
		switch rs := reachers[t]; {
		case len(rs) == 1:
			ownTypes[rs[0]] = append(ownTypes[rs[0]], t)
		case len(rs) > 1:
			shared = append(shared, t)
		case lastAPI[t.Parent] != nil && !s.packageScope(t.Parent):
			// The types no service reaches follow the last service of
			// the scope that declares them, under the scope's name.
			extra[lastAPI[t.Parent]] = append(extra[lastAPI[t.Parent]], t)
		default:
			rest = append(rest, t)
		}
	}
	for _, e := range s.errors {
		if rs := reachers[e]; len(rs) == 1 && len(s.apis) > 1 {
			ownErrors[rs[0]] = append(ownErrors[rs[0]], e)
			continue
		}
		errs = append(errs, e)
	}
	if len(s.apis) == 1 && len(shared)+len(rest)+len(extra) == 0 {
		// A tree's one service: its types are the reference's Types.
		rest = ownTypes[s.apis[0]]
		delete(ownTypes, s.apis[0])
	}

	var out []NavGroup
	for i, a := range s.apis {
		g := apiGroups[i]
		g.Types = typePages(ownTypes[a])
		g.Errors = typePages(ownErrors[a])
		out = append(out, g)
		if len(extra[a]) > 0 {
			out = append(out, NavGroup{Title: displayName(s, a.Parent), Pages: typePages(extra[a])})
		}
	}

	// The types more than one service reaches, then those none does, from
	// more than one scope by the scope that declares them.
	typesTitle := label("docs.nav.types")
	var scopes []*resolve.Node
	byScope := map[*resolve.Node][]*resolve.Node{}
	for _, t := range rest {
		sc := t.Parent
		if s.packageScope(sc) {
			sc = nil
		}
		if _, ok := byScope[sc]; !ok {
			scopes = append(scopes, sc)
		}
		byScope[sc] = append(byScope[sc], t)
	}
	if len(shared) > 0 {
		if _, ok := byScope[nil]; !ok {
			scopes = append([]*resolve.Node{nil}, scopes...)
		}
		byScope[nil] = append(shared, byScope[nil]...)
	}
	for _, sc := range scopes {
		title := typesTitle
		if sc != nil && (len(scopes) > 1 || len(s.apis) > 1) {
			title = displayName(s, sc)
		}
		out = append(out, NavGroup{Title: title, Pages: typePages(byScope[sc])})
	}
	if len(errs) > 0 {
		out = append(out, NavGroup{Title: label("docs.nav.errors"), Pages: typePages(errs)})
	}

	// Each format, its page heading the types its body declares.
	for _, f := range s.formats {
		p := page(f, displayName(s, f), "type")
		out = append(out, NavGroup{Title: p.Title, Head: p, Pages: typePages(byFormat[f])})
	}

	// The bindings: each facet and interface, and each binding of another
	// transport, in the order the tree writes them.
	if len(s.apis) > 0 {
		var bs []*Page
		seen := map[*bind.Facet]bool{}
		for _, b := range s.rpc().Bindings.Bindings {
			n, layout, title := b.Node, "binding", ""
			if b.Facet != nil {
				if seen[b.Facet] {
					continue
				}
				seen[b.Facet] = true
				n, layout = b.Facet.Node, "facet"
				if f := s.sparrowFacetOf(n); f != nil {
					title = f.Name
				}
			}
			if n.Name == "" || !s.own(n) || s.hidden(n) || !s.kept(n) {
				continue
			}
			if title == "" || annotation(s, n, "display") != nil {
				title = displayName(s, n)
				if annotation(s, n, "display") == nil {
					title = n.Name
				}
			}
			bs = append(bs, page(n, title, layout))
		}
		if len(bs) > 0 {
			out = append(out, NavGroup{Title: label("docs.nav.bindings"), Pages: bs})
		}
	}
	return out
}

// packageScope reports whether a scope is the tree's root or a package
// node: types declared there have no scope of their own to group them by.
func (s *Site) packageScope(n *resolve.Node) bool {
	return n == nil || n == s.Tree.Root || n.Name == "" || resolve.IsPackageNode(n)
}

// sparrowFacetOf is the Sparrow facet or interface a node declares, or nil.
func (s *Site) sparrowFacetOf(n *resolve.Node) *rpc.SparrowFacet {
	m := s.rpc()
	for _, fs := range [][]*rpc.SparrowFacet{m.Facets, m.Interfaces} {
		for _, f := range fs {
			if f.Node() == n {
				return f
			}
		}
	}
	return nil
}

// contractTree is the tree whose services, bindings and formats the
// reference reads: the tree's own, or the tree of the package the site
// presents where its subject is imported, as a project's docs present its
// spec.
func (s *Site) contractTree() *resolve.Tree {
	if s.Config.Subject == nil {
		return s.Tree
	}
	root := s.Config.Subject
	for root.Parent != nil {
		root = root.Parent
	}
	pkgs := append([]*resolve.Package(nil), s.Tree.Imports...)
	if s.Tree.Entry != nil {
		for sc := s.Tree.FileScope(s.Tree.Entry.ID); sc != nil; sc = sc.Parent {
			pkgs = append(pkgs, sc.Imports...)
		}
	}
	for _, p := range pkgs {
		if p != nil && p.Tree != nil && p.Tree.Root == root {
			return p.Tree
		}
	}
	return s.Tree
}

// aliasPage writes an alias's page: its declaration with the types it
// names linked, its docs, and where it's used.
func (s *Site) aliasPage(c *Ctx) error {
	n := c.Node
	c.W(`<section class="node type-page" id="`, attr(Anchor(n)), `">`)
	x := s.readTypeExpr(n.Value, n.ValueSite, nil)
	c.W(s.codeFrame("heron", s.relFile(n.Decl.File), `<span class="tk-type">`+esc(n.Name)+`</span> <span class="tk-punct">=</span> `+s.texprLinks(x), dedent(strings.TrimSpace(n.Decl.N.Text()), declIndent(n.Decl))))
	c.Prose(n)
	c.usedBy(n)
	c.W(`</section>`)
	return nil
}

// texprLinks writes a type with each of its own types and arguments
// linked to its page.
func (s *Site) texprLinks(x texpr) string {
	if x.name == "" {
		return x.html
	}
	h := `<span class="tk-type">` + esc(x.name) + `</span>`
	if x.decl != nil && s.own(x.decl) && s.pageOf[x.decl] != nil {
		h = s.linkHTML(x.decl, h, "code-ref")
	}
	if len(x.args) > 0 {
		var as []string
		for _, a := range x.args {
			as = append(as, s.texprLinks(a))
		}
		h += `<span class="tk-punct">(</span>` + strings.Join(as, `<span class="tk-punct">, </span>`) + `<span class="tk-punct">)</span>`
	}
	return h
}
