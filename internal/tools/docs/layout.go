package docs

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/web/tokens"
)

// RenderPage renders a page as a whole HTML document: the top bar, the
// navigation, the page and the right column.
func (s *Site) RenderPage(p *Page) (string, error) {
	f, err := s.PageFragment(p)
	if err != nil {
		return "", err
	}
	return s.document(p, f), nil
}

// PageFragment renders a page's content without the layout around it.
func (s *Site) PageFragment(p *Page) (*Fragment, error) {
	c := s.newCtx(p.Node, p, 1)
	var err error
	switch p.Layout {
	case "glossary":
		err = s.glossary(c)
	case "diagnostics":
		err = s.diagnosticsPage(c)
	case "features":
		err = s.featuresPage(c)
	case "gaps":
		err = s.gapsPage(c)
	case "releases":
		err = s.releasesPage(c)
	case "reference":
		err = s.referenceLanding(c)
	case "home", "hero":
		err = s.home(c)
	case "changelog":
		err = s.changelog(c)
	case "landing":
		err = s.landing(c)
	case "schema":
		err = s.schemaLanding(c)
	case "kind":
		err = s.kindPage(c)
	case "annotation":
		err = s.annotationPage(c)
	case "fragment":
		err = s.fragmentPage(c)
	case "facet":
		err = s.facetPage(c)
	case "binding":
		err = s.bindingPage(c)
	case "alias":
		err = s.aliasPage(c)
	default:
		err = c.render()
	}
	if err != nil {
		return nil, err
	}
	return c.fragment(), nil
}

// RenderNode renders one node as the docs show it, for the live preview:
// its page's content when it has a page, its own view otherwise.
func (s *Site) RenderNode(n *resolve.Node) (*Fragment, error) {
	if p := s.pageOf[n]; p != nil {
		f, err := s.PageFragment(p)
		if err != nil {
			return nil, err
		}
		f.HTML = `<h1 class="page-title">` + esc(p.Title) + `</h1>` + f.HTML
		return f, nil
	}
	c := s.newCtx(n, s.anchorOf[n], 1)
	if err := c.render(); err != nil {
		return nil, err
	}
	return c.fragment(), nil
}

// RenderFile renders every top-level node of one file, for previewing a
// file as a whole.
func (s *Site) RenderFile(file resolve.FileID) (*Fragment, error) {
	out := &Fragment{}
	islands := map[string]bool{}
	var nodes []*resolve.Node
	s.walk(func(n *resolve.Node) {
		if d := n.Decl.Holder(); d.File == nil || d.File.ID != file || !s.own(n) {
			return
		}
		for a := n.Parent; a != nil; a = a.Parent {
			if d := a.Decl.Holder(); d.File != nil && d.File.ID == file {
				return
			}
		}
		nodes = append(nodes, n)
	})
	var b strings.Builder
	for _, n := range nodes {
		f, err := s.RenderNode(n)
		if err != nil {
			return nil, err
		}
		b.WriteString(f.HTML)
		out.Outline = append(out.Outline, f.Outline...)
		for _, i := range f.Islands {
			islands[i] = true
		}
		out.Aside += f.Aside
	}
	out.HTML = b.String()
	for k := range islands {
		out.Islands = append(out.Islands, k)
	}
	sort.Strings(out.Islands)
	return out, nil
}

func (s *Site) home(c *Ctx) error {
	if hn := s.homeOf(); hn != nil {
		return s.renderHomeKind(c, hn)
	}
	n := s.homeNode()
	if h := s.proseHTML(n); h != "" {
		c.W(`<div class="lead prose">`, h, `</div>`)
	}
	// The package's goals open its home page, before the tiles.
	d := c.at(n, c.Level)
	for _, ch := range n.Children {
		if s.isIntent(ch) && s.shown(ch) && s.pageOf[ch] == nil {
			if err := d.Render(ch); err != nil {
				return err
			}
		}
	}
	s.homeTiles(c)
	// The nodes the root holds that have no page of their own still have
	// their place here.
	for _, ch := range s.inOrder(n.Children) {
		if !s.shown(ch) || s.pageOf[ch] != nil || s.isIntent(ch) {
			continue
		}
		if err := d.Render(ch); err != nil {
			return err
		}
	}
	return nil
}

func (s *Site) glossary(c *Ctx) error {
	terms := append([]*resolve.Node(nil), s.terms...)
	sort.SliceStable(terms, func(i, j int) bool {
		return strings.ToLower(termName(s, terms[i])) < strings.ToLower(termName(s, terms[j]))
	})
	c.W(`<dl class="glossary">`)
	letter := ""
	for _, t := range terms {
		name := termHeading(s, t)
		if l := strings.ToUpper(name[:1]); l != letter {
			letter = l
			c.W(`<div class="letter" id="letter-`, attr(l), `">`, esc(l), `</div>`)
			*c.outline = append(*c.outline, Heading{ID: "letter-" + l, Title: l, Level: 2})
		}
		c.W(`<div class="term" id="`, attr(Anchor(t)), `"><dt class="term-name">`, s.linkHTML(t, esc(name), ""))
		if al := termAliases(t); len(al) > 0 {
			c.W(`<span class="aliases">`, esc(strings.Join(al, ", ")), `</span>`)
		}
		c.W(`</dt><dd><div class="prose">`, s.proseHTML(t), `</div></dd></div>`)
	}
	c.W(`</dl>`)
	return nil
}

// breadcrumb is the path of pages and sections down to a page.
func (s *Site) breadcrumb(p *Page) []*Page {
	var out []*Page
	for x := p.Parent; x != nil; x = x.Parent {
		out = append([]*Page{x}, out...)
	}
	return out
}

func (s *Site) document(p *Page, f *Fragment) string {
	var b strings.Builder
	a := s.Opts.Assets
	title := p.Title
	if p != s.Home {
		title += " · " + s.title()
	}
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">`)
	// The canvas takes the theme's scheme before the stylesheet arrives.
	b.WriteString(`<meta name="color-scheme" content="dark light">`)
	b.WriteString(`<title>` + esc(title) + `</title>`)
	b.WriteString(s.headMeta(p, title))
	b.WriteString(s.favicon())
	b.WriteString(canvasStyle())
	b.WriteString(themeScript)
	b.WriteString(`<link rel="stylesheet" href="` + a + `docs.css?v=` + assetVersion("docs.css") + `">`)
	if s.Theme != nil {
		b.WriteString(`<link rel="stylesheet" href="` + a + `theme/theme.css?v=` + contentVersion(s.Theme.CSS) + `">`)
	}
	// The page paints whole: never before its frame, the navigation and
	// the right column, are parsed, so nothing pops in after first paint.
	b.WriteString(`<link rel="expect" href="#` + layoutID + `" blocking="render">`)
	lensName := ""
	if s.Opts.Lens != nil {
		lensName = s.Opts.Lens.Name
	}
	b.WriteString(`</head><body data-layout="` + attr(p.Layout) + `" data-page="` + attr(s.pageLink(p.File)) + `" data-root="` + attr(s.rootRel(p.File)) + `" data-lens="` + attr(lensName) + `">`)
	b.WriteString(`<a class="skip" href="#main">` + esc(label("docs.action.skip")) + `</a>`)
	s.topbar(&b, p)
	cls := "layout"
	if f.Aside != "" {
		cls += " has-examples"
	}
	hero := p.Layout == "hero"
	if p.Layout == "landing" || hero {
		cls += " no-sidebar"
	}
	b.WriteString(`<div class="` + cls + `" id="` + layoutID + `">`)
	if p.Layout != "landing" && !hero {
		s.sidebar(&b, p)
	}
	b.WriteString(`<main id="main" class="page">`)
	if crumbs := s.breadcrumb(p); len(crumbs) > 0 {
		b.WriteString(`<nav class="crumbs" aria-label="` + attr(label("docs.label.breadcrumb")) + `"><ol>`)
		for _, c := range crumbs {
			b.WriteString(`<li><a href="` + attr(s.href(c.File)) + `">` + esc(c.Title) + `</a></li>`)
		}
		b.WriteString(`</ol></nav>`)
	} else if p.Area != nil && p != s.Home && len(s.Areas) > 1 && !s.isSitePage(p) && p.Area.Key == "reference" && p != p.Area.Landing {
		crumb := esc(p.Area.Title)
		if l := p.Area.Landing; l != nil {
			crumb = `<a href="` + attr(s.href(l.File)) + `">` + crumb + `</a>`
		}
		b.WriteString(`<nav class="crumbs" aria-label="` + attr(label("docs.label.breadcrumb")) + `"><ol><li>` + crumb + `</li></ol></nav>`)
	}
	if l := s.lockup(p.Title); !hero && p == s.Home && l != "" {
		b.WriteString(`<h1 class="page-title has-lockup">` + l + `</h1>`)
	} else if !hero {
		b.WriteString(`<h1 class="page-title">` + s.nodeIcon(p.Node, "icon title-icon") + strings.Replace(p.icon, `class="icon"`, `class="icon title-icon"`, 1) + esc(p.Title) + s.kindTag(p.Node) + `</h1>`)
	}
	b.WriteString(s.slotHTML(nil, "before", ""))
	b.WriteString(f.HTML)
	b.WriteString(s.slotHTML(nil, "after", ""))
	if !hero {
		s.prevNext(&b, p)
	}
	b.WriteString(`</main>`)
	b.WriteString(`<aside class="aside">`)
	// The outline first, above an op's examples, so the reader always finds
	// where they are at the top of the column. An outline of one heading
	// says nothing the page's title doesn't.
	if ol := s.outline(p, f); len(ol) > 1 {
		b.WriteString(`<nav class="outline" aria-label="` + attr(label("docs.label.outline")) + `"><div class="label">` + esc(label("docs.label.on_this_page")) + `</div><ul>`)
		for _, h := range ol {
			bind := ""
			if h.Binding != "" {
				bind = ` data-binding="` + attr(h.Binding) + `"`
				if h.Hidden {
					bind += " hidden"
				}
			}
			b.WriteString(fmt.Sprintf(`<li class="l%d"%s><a href="#%s">%s%s</a></li>`, h.Level, bind, attr(h.ID), s.nodeIcon(s.nodeByAnchor(h.ID), "icon kind-icon"), esc(h.Title)))
		}
		b.WriteString(`</ul></nav>`)
	}
	if f.Aside != "" {
		b.WriteString(f.Aside)
	}
	b.WriteString(`</aside>`)
	if s.hasBindings() {
		// The binding the reader picked last, applied before the page paints.
		b.WriteString(bindingScript)
	}
	b.WriteString(`</div>`)
	b.WriteString(`<script src="` + attr(s.Opts.Data) + `" defer></script>`)
	b.WriteString(`<script src="` + a + `docs.js?v=` + assetVersion("docs.js") + `" defer></script>`)
	if s.Theme != nil && s.Theme.JS != nil {
		b.WriteString(`<script type="module" src="` + a + `theme/theme.js?v=` + contentVersion(s.Theme.JS) + `"></script>`)
	}
	b.WriteString(`</body></html>`)
	return relink(b.String(), s.rootRel(p.File))
}

func (s *Site) topbar(b *strings.Builder, p *Page) {
	b.WriteString(`<header class="topbar"><div class="topbar-in">`)
	if p.Layout != "hero" { // a hero page has no navigation to open
		b.WriteString(`<button type="button" class="icon-btn nav-toggle" aria-label="` + attr(label("docs.action.menu")) + `" aria-expanded="false" data-island="nav">` + iconMenu + `</button>`)
	}
	mark, cls := s.logoMark()
	b.WriteString(`<a class="` + cls + `" href="` + attr(s.href(s.Home.File)) + `">` + mark + `<span>` + esc(s.title()) + `</span></a>`)
	if tabs := s.tabs(p); len(tabs) > 1 {
		b.WriteString(`<nav class="tabs" aria-label="` + attr(label("docs.label.sections")) + `">`)
		for _, t := range tabs {
			if len(t.items) > 0 {
				s.tabMenu(b, t)
				continue
			}
			cur := ""
			if t.cur {
				cur = ` aria-current="true"`
			}
			b.WriteString(`<a href="` + attr(s.href(t.first.File)) + `"` + cur + `>` + esc(t.title) + `</a>`)
		}
		b.WriteString(`</nav>`)
	}
	b.WriteString(s.slotHTML(nil, "header", ""))
	b.WriteString(`<div class="topbar-end">`)
	b.WriteString(`<button type="button" class="search-btn" data-island="search" aria-label="` + attr(label("docs.action.search")) + `">` + iconSearch + `<span>` + esc(label("docs.action.search")) + `</span><kbd>⌘K</kbd></button>`)
	s.lensSwitch(b, p)
	// The switch shows where there's a version to switch to.
	if s.Opts.Version != "" || len(s.Opts.Versions) > 0 {
		s.versionSwitch(b)
	}
	b.WriteString(`<button type="button" class="icon-btn theme" data-island="theme" aria-label="` + attr(label("docs.action.theme")) + `">` + iconTheme + `</button>`)
	b.WriteString(`</div></div></header>`)
}

// versionSwitch writes the version select: the version shown, then the
// others the site offers.
func (s *Site) versionSwitch(b *strings.Builder) {
	b.WriteString(`<div class="version" data-island="version"><select aria-label="` + attr(label("docs.label.version")) + `">`)
	cur := s.Opts.Version
	if cur == "" {
		cur = label("docs.version.current")
	}
	b.WriteString(`<option value="" selected>` + esc(cur) + `</option>`)
	for _, v := range s.Opts.Versions {
		if v == s.Opts.Version {
			continue
		}
		b.WriteString(`<option value="` + attr(v) + `">` + esc(v) + `</option>`)
	}
	b.WriteString(`</select></div>`)
}

// lensSwitch writes the switch between the site's lenses, each a link to
// the same place in that lens.
func (s *Site) lensSwitch(b *strings.Builder, p *Page) {
	if s.lenses == nil || len(s.lenses.sites) < 2 {
		return
	}
	// A dropdown of plain links, which works without a script; the lens
	// island draws it as the version switch's select.
	b.WriteString(`<div class="lens-switch" data-island="lens"><details class="lens-menu"><summary aria-label="` + attr(label("docs.label.lens")) + `"><span class="caption">` + esc(label("docs.label.view")) + `</span><span class="v">` + esc(s.Opts.Lens.Title) + `</span></summary><nav aria-label="` + attr(label("docs.label.lens")) + `"><ul>`)
	for _, o := range s.lenses.sites {
		cur := ""
		if o == s {
			cur = ` aria-current="true"`
		}
		b.WriteString(`<li><a href="` + attr(s.lensHref(p, o)) + `" data-lens="` + attr(o.Opts.Lens.Name) + `"` + cur + `>` + esc(o.Opts.Lens.Title) + `</a></li>`)
	}
	b.WriteString(`</ul></nav></details></div>`)
}

func (s *Site) firstPage(a *Area) *Page {
	if a.Landing != nil {
		return a.Landing
	}
	if len(a.Pages) > 0 {
		return a.Pages[0]
	}
	for _, g := range a.Groups {
		if len(g.Pages) > 0 {
			return g.Pages[0]
		}
	}
	return nil
}

// tab is an entry of the top bar's tabs: an area, current when the page
// is in it, linking to its first page; or a group's menu, its items the
// group's areas, current when one of them is.
type tab struct {
	area  *Area
	title string
	first *Page
	cur   bool
	items []tab
}

// tabs are the top bar's tabs: one per area in the site's order, but the
// Reference, which the sidebar's site group links, the areas of the area
// switcher, which share one tab at the place of the first of them,
// titled as the one the page is in, else as the first, and the areas of a
// group, which share one menu at the place of the first of them, or a tab
// titled as the group where the lens keeps one of them alone.
func (s *Site) tabs(p *Page) []tab {
	var out []tab
	menu := false
	groups := map[*GroupDecl]int{}
	for _, a := range s.Areas {
		if a.Key == "reference" {
			continue
		}
		if a.Menu {
			if menu {
				continue
			}
			menu = true
			if p.Area != nil && p.Area.Menu {
				a = p.Area
			}
		}
		f := s.firstPage(a)
		if f == nil {
			continue
		}
		t := tab{area: a, title: a.Title, first: f, cur: p.Area == a}
		if g := a.Group; g != nil {
			i, ok := groups[g]
			if !ok {
				i = len(out)
				groups[g] = i
				out = append(out, tab{title: g.Title})
			}
			out[i].items = append(out[i].items, t)
			out[i].cur = out[i].cur || t.cur
			continue
		}
		out = append(out, t)
	}
	for i, t := range out {
		if len(t.items) == 1 {
			one := t.items[0]
			one.title = t.title
			out[i] = one
		}
	}
	return out
}

// tabMenu writes a group's entry of the top bar: its title, opening to
// each of its areas with its icon, its title and its description, or the
// first sentence of its first node's prose, each a plain link that works
// without a script.
func (s *Site) tabMenu(b *strings.Builder, t tab) {
	cur := ""
	if t.cur {
		cur = ` data-current`
	}
	b.WriteString(`<details class="tab-menu"` + cur + `><summary>` + esc(t.title) + `</summary><ul>`)
	for _, x := range t.items {
		cur := ""
		if x.cur {
			cur = ` aria-current="true"`
		}
		b.WriteString(`<li><a href="` + attr(s.href(x.first.File)) + `"` + cur + `><span class="tab-menu-title">` + s.areaIcon(x.area) + esc(x.title) + `</span>`)
		if t := s.areaText(x.area); t != "" {
			b.WriteString(`<span class="tab-menu-text">` + t + `</span>`)
		}
		b.WriteString(`</a></li>`)
	}
	b.WriteString(`</ul></details>`)
}

// areaText is the sentence a menu describes an area by, as HTML: its own
// `description`, or else the first sentence of its first node's prose.
func (s *Site) areaText(a *Area) string {
	if a.Description != "" {
		return esc(a.Description)
	}
	if a.Node == nil {
		return ""
	}
	return firstSentence(inlineParagraph(s.proseHTML(a.Node)))
}

// areaIcon is the icon an area shows: the one it names, or its first
// node's own.
func (s *Site) areaIcon(a *Area) string {
	if a.Icon != "" {
		if ic := s.namedIcon(a.Icon, "icon"); ic != "" {
			return ic
		}
	}
	return s.ownIcon(a.Node)
}

// referenceArea is the site's Reference area, nil when it has none or
// the area has no page.
func (s *Site) referenceArea() *Area {
	for _, a := range s.Areas {
		if a.Key == "reference" && s.firstPage(a) != nil {
			return a
		}
	}
	return nil
}

// menuAreas are the areas of the area switcher.
func (s *Site) menuAreas() []*Area {
	var out []*Area
	for _, a := range s.Areas {
		if a.Menu && s.firstPage(a) != nil {
			out = append(out, a)
		}
	}
	return out
}

// isSitePage reports whether a page is one of the whole site's, as the
// glossary is.
func (s *Site) isSitePage(p *Page) bool {
	for _, q := range s.sitePages {
		if q == p {
			return true
		}
	}
	return false
}

// areaSwitch writes the area switcher at the top of the sidebar of a page
// in one of its areas: the current area, opening to every area of the
// switcher with its icon and the first sentence of its prose, each a
// plain link that works without a script.
func (s *Site) areaSwitch(b *strings.Builder, a *Area) {
	areas := s.menuAreas()
	if !a.Menu || len(areas) == 0 {
		return
	}
	b.WriteString(`<details class="area-switch"><summary aria-label="` + attr(label("docs.label.area")) + `"><span class="area-switch-cur">` + s.areaIcon(a) + `<span class="t">` + esc(a.Title) + `</span></span></summary><ul>`)
	for _, x := range areas {
		cur := ""
		if x == a {
			cur = ` aria-current="true"`
		}
		b.WriteString(`<li><a href="` + attr(s.href(s.firstPage(x).File)) + `"` + cur + `><span class="area-switch-title">` + s.areaIcon(x) + esc(x.Title) + `</span>`)
		if t := s.areaText(x); t != "" {
			b.WriteString(`<span class="area-switch-text">` + t + `</span>`)
		}
		b.WriteString(`</a></li>`)
	}
	b.WriteString(`</ul></details>`)
}

func (s *Site) sidebar(b *strings.Builder, p *Page) {
	a := p.Area
	if a == nil {
		a = s.Areas[0]
	}
	b.WriteString(`<nav class="sidebar" aria-label="` + attr(label("docs.label.navigation")) + `">`)
	s.areaSwitch(b, a)
	b.WriteString(`<div class="sidebar-in">`)
	if tabs := s.tabs(p); len(tabs) > 1 {
		// On narrow screens the tabs move into the sidebar.
		b.WriteString(`<div class="nav-areas">`)
		var entries []tab
		for _, t := range tabs {
			if len(t.items) > 0 {
				entries = append(entries, t.items...)
			} else {
				entries = append(entries, t)
			}
		}
		for _, t := range entries {
			cur := ""
			if t.cur {
				cur = ` aria-current="true"`
			}
			b.WriteString(`<a href="` + attr(s.href(t.first.File)) + `"` + cur + `>` + esc(t.title) + `</a>`)
		}
		b.WriteString(`</div>`)
	}
	// pad says whether an entry's list holds an entry with an icon, so
	// an entry without one keeps an icon's space and the names line up.
	// sub says the entry is a sub-item: a branch's child, at any depth, or
	// an entry of a group that opens. A sub-item never shows an icon; its
	// text starts where its parent's does, and the guide runs down the
	// column of the parent's icon.
	var item func(q *Page, pad, sub bool)
	item = func(q *Page, pad, sub bool) {
		cur := ""
		if q == p {
			cur = ` aria-current="page"`
		}
		link := &strings.Builder{}
		bb := b
		b = link
		b.WriteString(`<a href="` + attr(s.href(q.File)) + `"` + cur + `>`)
		if q.Layout == "op" && (q.Method != "" || len(q.BindMethods) > 0) {
			b.WriteString(`<span class="m m-` + strings.ToLower(attr(q.Method)) + `"`)
			for _, bm := range q.BindMethods {
				b.WriteString(` data-m-` + bm[0] + `="` + attr(bm[1]) + `"`)
			}
			b.WriteString(`>` + esc(q.Method) + `</span>`)
		}
		if q.Layout != "op" && !sub {
			if ic := s.navIcon(q); ic != "" {
				b.WriteString(ic)
			} else if ic := s.topNavIcon(q, a); ic != "" {
				b.WriteString(ic)
			} else if pad {
				b.WriteString(navBlank)
			}
		}
		b.WriteString(`<span class="t">` + esc(q.Title) + `</span>`)
		if q.Layout == "op" && q.Node != nil && deprecatedBadge(q.Node) != "" {
			b.WriteString(`<span class="nav-deprecated" title="` + attr(label("docs.label.deprecated")) + `">` + esc(label("docs.label.deprecated")) + `</span>`)
		}
		b.WriteString(`</a>`)
		b = bb
		if len(q.Children) == 0 || q.Layout == "api" {
			b.WriteString(`<li>` + link.String() + `</li>`)
			return
		}
		// A branch: the whole tree is on the page, each branch a disclosure
		// that opens in place, the current page's ancestors open. Its label
		// navigates; the chevron beside it opens and closes it.
		open := ""
		if s.within(p, q) {
			open = " open"
		}
		b.WriteString(`<li><details class="nav-branch" data-key="` + attr(q.File) + `"` + open + `><summary>` + link.String() + `</summary><ul>`)
		for _, c := range q.Children {
			item(c, false, true)
		}
		b.WriteString(`</ul></details></li>`)
	}
	if len(a.Pages) > 0 {
		b.WriteString(`<ul class="nav">`)
		var top []*Page
		for _, q := range a.Pages {
			if q != s.Home {
				top = append(top, q)
			}
		}
		for _, q := range top {
			item(q, true, false)
		}
		b.WriteString(`</ul>`)
	}
	part := ""
	for _, g := range a.Groups {
		if g.Part != "" && g.Part != part {
			// A part of the area, as the Reference's API, Schema and CLI.
			part = g.Part
			b.WriteString(`<div class="nav-part">` + esc(part) + `</div>`)
		}
		if g.Fold {
			// A group that opens, closed unless the page is one of its own.
			open := ""
			for _, q := range g.Pages {
				if q == p {
					open = " open"
				}
			}
			b.WriteString(`<div class="nav-group"><details class="nav-types nav-fold" data-key="fold:` + attr(g.Title) + `"` + open + `><summary>` + esc(g.Title) + `<span class="count">` + fmt.Sprint(len(g.Pages)) + `</span></summary><ul class="nav">`)
			for _, q := range g.Pages {
				item(q, false, true)
			}
			b.WriteString(`</ul></details></div>`)
			continue
		}
		b.WriteString(`<div class="nav-group">`)
		switch {
		case g.Head != nil:
			cur := ""
			if g.Head == p {
				cur = ` aria-current="page"`
			}
			b.WriteString(`<a class="label" href="` + attr(s.href(g.Head.File)) + `"` + cur + `>` + s.ownIcon(g.Head.Node) + esc(g.Title) + `</a>`)
		case g.Title != "":
			var gn *resolve.Node
			if len(g.Pages) > 0 && g.Pages[0].Layout == "api" {
				gn = g.Pages[0].Node
			}
			b.WriteString(`<div class="label">` + s.ownIcon(gn) + esc(g.Title) + `</div>`)
		}
		b.WriteString(`<ul class="nav">`)
		var listed []*Page
		for _, q := range g.Pages {
			if q.Layout != "api" {
				listed = append(listed, q)
			}
		}
		pad := s.anyNavIcon(listed)
		for _, q := range listed {
			item(q, pad, false)
		}
		b.WriteString(`</ul>`)
		for _, fold := range []struct {
			key, title string
			pages      []*Page
		}{{"types:", label("docs.nav.types"), g.Types}, {"errors:", label("docs.nav.errors"), g.Errors}} {
			if len(fold.pages) == 0 {
				continue
			}
			// An api's types and errors, after its ops: closed unless the
			// page is one of them.
			open := ""
			for _, q := range fold.pages {
				if q == p {
					open = " open"
				}
			}
			b.WriteString(`<details class="nav-types" data-key="` + fold.key + attr(fold.pages[0].File) + `"` + open + `><summary>` + esc(fold.title) + `<span class="count">` + fmt.Sprint(len(fold.pages)) + `</span></summary><ul class="nav">`)
			for _, q := range fold.pages {
				item(q, false, true)
			}
			b.WriteString(`</ul></details>`)
		}
		b.WriteString(`</div>`)
	}
	ref := s.referenceArea()
	if len(s.sitePages) > 0 || ref != nil {
		// The Reference and the pages of the whole site close every
		// area's navigation.
		b.WriteString(`<div class="nav-group nav-site"><ul class="nav">`)
		pad := ref != nil || s.anyNavIcon(s.sitePages)
		if ref != nil {
			cur := ""
			if a == ref && !s.isSitePage(p) {
				cur = ` aria-current="true"`
			}
			b.WriteString(`<li><a href="` + attr(s.href(s.firstPage(ref).File)) + `"` + cur + `>` + s.namedIcon(siteIcons["reference"], "icon") + `<span class="t">` + esc(ref.Title) + `</span></a></li>`)
		}
		for _, q := range s.sitePages {
			item(q, pad, false)
		}
		b.WriteString(`</ul></div>`)
	}
	b.WriteString(s.slotHTML(nil, "sidebar", ""))
	b.WriteString(`</div></nav>`)
	b.WriteString(navScrollScript)
}

// navScrollScript puts the navigation back as the reader left it, before
// the page paints. First the tree: the branches open on the last page of
// the same lens's site and site area open again (kept in localStorage, so
// a reload keeps them too), beside the current page's ancestors, which the
// page opens itself. Then the scroll: the entry that was followed stays
// where it was on screen, and otherwise the scroll position is kept. The
// current page's entry is then scrolled into view if it isn't. docs.js
// saves the open branches as they change, and the position and the entry
// followed as a page is left.
const navScrollScript = `<script>(function(){var n=document.currentScript.previousElementSibling,l=document.querySelector(".logo"),t=document.querySelector('.tabs [aria-current]'),a=n.querySelector('[aria-current="page"]'),k=l?l.href+(t?" "+t.href:""):"",v=null,o=null;` +
	`try{o=JSON.parse(localStorage.getItem("heron-tree:"+k))}catch(e){}` +
	`if(o&&o.forEach)o.forEach(function(x){var d=n.querySelector('details[data-key="'+String(x).replace(/["\\]/g,"")+'"]');if(d)d.open=true});` +
	`try{v=l&&JSON.parse(sessionStorage.getItem("heron-nav:"+k))}catch(e){}` +
	`if(typeof v==="number")v={t:v};` +
	`if(v&&typeof v==="object"){if(a&&v.h&&v.h===a.getAttribute("href")&&typeof v.y==="number")n.scrollTop+=a.getBoundingClientRect().top-n.getBoundingClientRect().top-v.y;else if(typeof v.t==="number")n.scrollTop=v.t}` +
	`if(a){var r=a.getBoundingClientRect(),b=n.getBoundingClientRect();if(r.top<b.top||r.bottom>b.bottom)a.scrollIntoView({block:"nearest"})}})()</script>`

// themeScript applies the reader's chosen theme before the stylesheet
// and the first paint; without one the system's preference holds.
// themeScript also settles the promises of a page transition the browser
// skips (as it does for pages opened from file://), so a skipped
// transition is never an unhandled rejection, including one the browser
// rejects before the page's pageswap or pagereveal handler sees it.
const themeScript = `<script>try{var t=localStorage.getItem("heron-theme");if(t==="dark"||t==="light")document.documentElement.dataset.theme=t}catch(e){}` +
	`["pageswap","pagereveal"].forEach(function(k){addEventListener(k,function(e){var v=e.viewTransition;if(v){[v.ready,v.finished,v.updateCallbackDone].forEach(function(q){q&&q.catch(function(){})})}})});` +
	`addEventListener("unhandledrejection",function(e){var r=e.reason;if(r&&(r.name==="InvalidStateError"||r.name==="AbortError")&&/transition/i.test(r.message))e.preventDefault()})</script>`

// canvasStyle colours the canvas in the page's theme from the first
// frame any engine paints, before the stylesheet has loaded: the page
// background of each theme, keyed off the theme the reader chose
// (data-theme, set by themeScript) or else the system's preference. It's
// in the heron layer, so docs.css and a theme package's layer win over it
// once they load.
var canvasStyle = sync.OnceValue(func() string {
	dark, light := "#0a0a0a", "#ffffff"
	if set, err := tokens.Load(); err == nil {
		for _, c := range set.Colors {
			if c.Name == "bg-page" {
				dark, light = c.Dark, c.Light
			}
		}
	}
	d := "color-scheme:dark;background:" + dark
	l := "color-scheme:light;background:" + light
	return `<style>@layer heron{html{` + d + `}html[data-theme=light]{` + l + `}@media (prefers-color-scheme: light){html:not([data-theme=dark]){` + l + `}}}</style>`
})

// layoutID is the id of a page's frame, which the page's render-blocking
// link waits for.
const layoutID = "h-layout"

// within reports whether page p is q or below it.
func (s *Site) within(p, q *Page) bool {
	for x := p; x != nil; x = x.Parent {
		if x == q {
			return true
		}
	}
	return false
}

// methodShort is a method as the navigation's fixed-width column shows it.
func methodShort(m string) string {
	switch m {
	case "DELETE":
		return "DEL"
	case "PATCH":
		return "PATCH"
	}
	return m
}

func (s *Site) prevNext(b *strings.Builder, p *Page) {
	if p.prev == nil && p.next == nil {
		return
	}
	b.WriteString(`<nav class="prevnext" aria-label="` + attr(label("docs.label.pages")) + `">`)
	if p.prev != nil {
		b.WriteString(`<a class="prev" href="` + attr(s.href(p.prev.File)) + `"><span class="label">` + esc(label("docs.label.previous")) + `</span><span class="t">` + esc(p.prev.Title) + `</span></a>`)
	} else {
		b.WriteString(`<span></span>`)
	}
	if p.next != nil {
		b.WriteString(`<a class="next" href="` + attr(s.href(p.next.File)) + `"><span class="label">` + esc(label("docs.label.next")) + `</span><span class="t">` + esc(p.next.Title) + `</span></a>`)
	}
	b.WriteString(`</nav>`)
}

const (
	iconSearch = `<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><circle cx="7" cy="7" r="4.5" fill="none" stroke="currentColor" stroke-width="1.4"/><path d="M10.5 10.5 14 14" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>`
	iconTheme  = `<svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true"><circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M8 2.5a5.5 5.5 0 0 1 0 11z" fill="currentColor"/></svg>`
	iconMenu   = `<svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true"><path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/></svg>`
)

// outline is a page's outline: its headings, the sections and the nodes
// rendered as headings, in the order the page shows them, the same in
// every lens. What's on a page is here, and the navigation lists pages
// alone.
func (s *Site) outline(p *Page, f *Fragment) []Heading { return f.Outline }
