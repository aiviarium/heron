package docs

import (
	"html"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// MountCard is a mounted site as the home page shows it.
type MountCard struct {
	Path, Title, Text string
	// Logo and LogoLight are the mounted site's theme logo, from its own
	// folder, or "".
	Logo, LogoLight string
}

// homeOf is the tree's `home { … }`, or nil.
func (s *Site) homeOf() *resolve.Node {
	var found *resolve.Node
	var walk func(n *resolve.Node, depth int)
	walk = func(n *resolve.Node, depth int) {
		for _, ch := range n.Children {
			if found != nil {
				return
			}
			if s.kindPath(ch) == "site.home" {
				found = ch
				return
			}
			if depth < 3 && ch.Shape != resolve.ShapeSet && ch.Shape != resolve.ShapeValue {
				walk(ch, depth+1)
			}
		}
	}
	if s.Config.Subject != nil {
		walk(s.Config.Subject, 1)
	}
	if found == nil {
		walk(s.Tree.Root, 0)
	}
	return found
}

func fieldStrings(n *resolve.Node, name string) []string {
	c := n.Child(name)
	if c == nil || c.Value == nil {
		return nil
	}
	arr, ok := c.Value.(ast.ArrayExpr)
	if !ok {
		return nil
	}
	var out []string
	for _, e := range arr.Exprs() {
		if v, ok := resolve.StringValue(e.Syntax()); ok {
			out = append(out, v)
		}
	}
	return out
}

// renderHomeKind writes a `home { … }` as the home page: tagline, prose,
// actions, its blocks, then the mounted sites.
func (s *Site) renderHomeKind(c *Ctx, hn *resolve.Node) error {
	title := esc(displayName(s, hn))
	cls := "home-title"
	if l := s.lockup(displayName(s, hn)); l != "" {
		title, cls = l, "home-title has-lockup"
	}
	c.W(`<div class="home-hero"><h1 class="`, cls, `">`, title, `</h1>`)
	if t := fieldString(hn, "tagline"); t != "" {
		c.W(`<p class="home-tagline">`, esc(t), `</p>`)
	}
	if h := s.proseHTML(hn); h != "" {
		c.W(`<div class="lead prose">`, h, `</div>`)
	}
	var actions []string
	for _, ch := range hn.Children {
		if s.kindPath(ch) != "site.action" {
			continue
		}
		href := fieldString(ch, "href")
		if to := ch.Child("to"); to != nil && to.Value != nil {
			if t := s.refTarget(to.Value.Syntax(), to.ValueSite); t != nil {
				href = s.URL(t)
			}
		}
		if href == "" {
			continue
		}
		cls := "home-action"
		if len(actions) == 0 {
			cls += " primary"
		}
		actions = append(actions, `<a class="`+cls+`" href="`+attr(href)+`">`+esc(displayName(s, ch))+`</a>`)
	}
	if len(actions) > 0 {
		c.W(`<div class="home-actions">`, strings.Join(actions, ""), `</div>`)
	}
	c.W(`</div>`)
	d := c.at(hn, c.Level)
	for _, ch := range s.inOrder(hn.Children) {
		k := s.kindPath(ch)
		if k == "site.action" || ch.Shape == resolve.ShapeSet || ch.Shape == resolve.ShapeValue || !s.shown(ch) {
			continue
		}
		if err := d.Render(ch); err != nil {
			return err
		}
	}
	if len(s.Opts.Mounts) > 0 {
		c.W(`<section class="site-cards"><h2 class="site-cards-title">`, esc(label("docs.heading.sites")), `</h2><ul>`)
		for _, m := range s.Opts.Mounts {
			base := lensRel(s.Opts.Lens, nil) + m.Path + "/"
			c.W(`<li><a class="site-card" href="`, attr(base), `">`)
			switch {
			case m.Logo != "" && m.LogoLight != "":
				c.W(`<span class="site-card-title"><img class="site-card-logo mark-dark" src="`, attr(base+m.Logo), `" alt="`, attr(m.Title), `"><img class="site-card-logo mark-light" src="`, attr(base+m.LogoLight), `" alt="`, attr(m.Title), `"></span>`)
			case m.Logo != "":
				c.W(`<span class="site-card-title"><img class="site-card-logo" src="`, attr(base+m.Logo), `" alt="`, attr(m.Title), `"></span>`)
			default:
				c.W(`<span class="site-card-title">`, esc(m.Title), `</span>`)
			}
			if m.Text != "" {
				c.W(`<span class="site-card-text">`, esc(m.Text), `</span>`)
			}
			c.W(`<span class="site-card-path">/`, esc(m.Path), `/ <span aria-hidden="true">→</span></span></a></li>`)
		}
		c.W(`</ul></section>`)
	}
	return nil
}

// byline is an article's date and authors.
func (s *Site) byline(n *resolve.Node) string {
	date := fieldString(n, "date")
	authors := fieldStrings(n, "authors")
	if date == "" && len(authors) == 0 {
		return ""
	}
	var parts []string
	if date != "" {
		parts = append(parts, `<time datetime="`+attr(date)+`">`+esc(date)+`</time>`)
	}
	if len(authors) > 0 {
		parts = append(parts, `<span class="byline-authors">`+esc(strings.Join(authors, ", "))+`</span>`)
	}
	return `<p class="byline">` + strings.Join(parts, ` · `) + `</p>`
}

// articles are a blog's articles, newest first.
func (s *Site) articles(blog *resolve.Node) []*resolve.Node {
	var out []*resolve.Node
	for _, ch := range blog.Children {
		if s.kindPath(ch) == "site.article" && s.kept(ch) {
			out = append(out, ch)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return fieldString(out[i], "date") > fieldString(out[j], "date") })
	return out
}

func renderBlog(c *Ctx) error {
	s, n := c.Site, c.Node
	c.W(`<article class="authored blog" id="`, attr(Anchor(n)), `" data-kind="site.blog">`)
	c.title("")
	if h := s.proseHTML(n); h != "" {
		c.W(`<div class="prose">`, h, `</div>`)
	}
	if as := s.articles(n); len(as) > 0 {
		c.W(`<ul class="blog-list">`)
		for _, a := range as {
			c.W(`<li><a href="`, attr(s.URL(a)), `">`, esc(displayName(s, a)), `</a>`)
			if d := fieldString(a, "date"); d != "" {
				c.W(` <time datetime="`, attr(d), `">`, esc(d), `</time>`)
			}
			if p := s.pageOf[a]; p != nil {
				if t := s.pageSentence(p); t != "" {
					c.W(`<p>`, t, `</p>`)
				}
			}
			c.W(`</li>`)
		}
		c.W(`</ul>`)
	}
	c.W(`</article>`)
	return nil
}

// blogOf is the blog a page's node is or belongs to, or nil.
func (s *Site) blogOf(p *Page) *resolve.Node {
	if p == nil || p.Node == nil {
		return nil
	}
	switch s.kindPath(p.Node) {
	case "site.blog":
		return p.Node
	case "site.article":
		if b := p.Node.Parent; b != nil && s.kindPath(b) == "site.blog" {
			return b
		}
	}
	return nil
}

// feedPath is where a blog's feed is written in the lens's folder: in
// its folder under clean URLs, else beside its page.
func (s *Site) feedPath(p *Page) string {
	if slug, ok := s.slugs[p.File]; ok && slug != "" {
		return slug + "/feed.xml"
	}
	return strings.TrimSuffix(p.File, filepath.Ext(p.File)) + ".xml"
}

// feedURL is a blog's feed address, or "" without a site URL.
func (s *Site) feedURL(blog *resolve.Node) string {
	p := s.pageOf[blog]
	if s.Config.URL == "" || p == nil {
		return ""
	}
	pre := ""
	if l := s.Opts.Lens; l != nil && l.Prefix != "" {
		pre = l.Prefix + "/"
	}
	return s.Config.URL + pre + s.feedPath(p)
}

// feed is a blog's Atom feed.
func (s *Site) feed(p *Page) []byte {
	blog := p.Node
	as := s.articles(blog)
	updated := "1970-01-01"
	if len(as) > 0 {
		if d := fieldString(as[0], "date"); d != "" {
			updated = d
		}
	}
	x := html.EscapeString
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n" + `<feed xmlns="http://www.w3.org/2005/Atom">` + "\n")
	b.WriteString(`<title>` + x(p.Title+" · "+s.title()) + `</title>` + "\n")
	b.WriteString(`<link href="` + x(s.pageURL(p)) + `"/>` + "\n")
	b.WriteString(`<link rel="self" href="` + x(s.feedURL(blog)) + `"/>` + "\n")
	b.WriteString(`<id>` + x(s.pageURL(p)) + `</id>` + "\n")
	b.WriteString(`<updated>` + x(updated) + `T00:00:00Z</updated>` + "\n")
	b.WriteString(`<author><name>` + x(s.title()) + `</name></author>` + "\n")
	for _, a := range as {
		ap := s.pageOf[a]
		if ap == nil {
			continue
		}
		u := s.pageURL(ap)
		d := fieldString(a, "date")
		if d == "" {
			d = updated
		}
		b.WriteString("<entry>\n<title>" + x(ap.Title) + "</title>\n")
		b.WriteString(`<link href="` + x(u) + `"/>` + "\n<id>" + x(u) + "</id>\n<updated>" + x(d) + "T00:00:00Z</updated>\n")
		for _, au := range fieldStrings(a, "authors") {
			b.WriteString("<author><name>" + x(au) + "</name></author>\n")
		}
		if t := plainText(s.pageSentence(ap)); t != "" {
			b.WriteString("<summary>" + x(t) + "</summary>\n")
		}
		b.WriteString("</entry>\n")
	}
	b.WriteString("</feed>\n")
	return []byte(b.String())
}
