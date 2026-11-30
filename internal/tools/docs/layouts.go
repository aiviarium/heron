package docs

import (
	"strings"

	"github.com/aiviarium/heron/internal/core/resolve"
)

// changelog renders a section in the changelog layout: each child section
// is an entry, its title in the margin and its notes beside it, in the
// order written.
func (s *Site) changelog(c *Ctx) error {
	n := c.Node
	c.Prose(n)
	c.W(`<div class="changelog">`)
	for _, ch := range n.Children {
		if !s.shown(ch) {
			continue
		}
		if s.kindPath(ch) != "doc.section" {
			if err := c.Render(ch); err != nil {
				return err
			}
			continue
		}
		d := c.at(ch, 2)
		d.W(`<article class="entry" id="`, attr(Anchor(ch)), `"><div class="entry-head">`)
		d.Heading(2, Anchor(ch), displayName(s, ch), "")
		d.W(`</div><div class="entry-body">`)
		d.Prose(ch)
		if err := d.childrenOrLinks(); err != nil {
			return err
		}
		d.W(`</div></article>`)
	}
	c.W(`</div>`)
	return nil
}

// landing renders a section in the landing layout: its prose as the lead,
// then a tile for each page below it.
func (s *Site) landing(c *Ctx) error {
	n := c.Node
	if h := s.proseHTML(n); h != "" {
		c.W(`<div class="lead prose">`, h, `</div>`)
	}
	p := c.Page
	var rest []*resolve.Node
	if p != nil && len(p.Children) > 0 {
		c.W(`<div class="tiles">`)
		for _, q := range p.Children {
			c.W(`<a class="tile" href="`, attr(s.href(q.File)), `"><span class="tile-title">`, s.nodeIcon(q.Node, "icon"), esc(q.Title), `</span>`)
			if q.Node != nil {
				if t := inlineParagraph(s.proseHTML(q.Node)); t != "" {
					c.W(`<span class="tile-text">`, t, `</span>`)
				}
			}
			c.W(`</a>`)
		}
		c.W(`</div>`)
	}
	for _, ch := range n.Children {
		if s.shown(ch) && (p == nil || s.pageOf[ch] == nil) {
			rest = append(rest, ch)
		}
	}
	for _, ch := range rest {
		if err := c.Render(ch); err != nil {
			return err
		}
	}
	return nil
}

// releasesPage lists what the docs block's releases loader returned, each
// release a heading with its date and a link to it, then its notes.
func (s *Site) releasesPage(c *Ctx) error {
	c.W(`<div class="changelog releases">`)
	for _, r := range s.Opts.Releases {
		id := "release-" + slug(r.Version)
		*c.outline = append(*c.outline, Heading{ID: id, Title: r.Version, Level: 2})
		c.W(`<section class="entry" id="`, attr(id), `"><h2>`)
		if r.URL != "" {
			c.W(`<a href="`, attr(r.URL), `">`, esc(r.Version), `</a>`)
		} else {
			c.W(esc(r.Version))
		}
		c.W(`</h2>`)
		if r.Date != "" {
			c.W(`<p class="date"><time datetime="`, attr(r.Date), `">`, esc(r.Date), `</time></p>`)
		}
		if notes := strings.TrimSpace(r.Notes); notes != "" {
			c.W(`<div class="prose">`)
			for _, para := range strings.Split(notes, "\n\n") {
				c.W(`<p>`, esc(strings.TrimSpace(para)), `</p>`)
			}
			c.W(`</div>`)
		}
		for _, kind := range []string{"added", "changed", "removed"} {
			var items []Change
			for _, ch := range r.Changes {
				if ch.Change == kind {
					items = append(items, ch)
				}
			}
			if len(items) == 0 {
				continue
			}
			c.W(`<h3>`, esc(label("docs.release."+kind)), `</h3><ul class="changes">`)
			for _, ch := range items {
				title := esc(ch.Title)
				if n := s.Tree.Find(ch.Path); n != nil && kind != "removed" {
					title = s.linkHTML(n, title, "")
				}
				c.W(`<li>`, title, ` <code>`, esc(ch.Path), `</code></li>`)
			}
			c.W(`</ul>`)
		}
		c.W(`</section>`)
	}
	c.W(`</div>`)
	return nil
}

// slug makes text an id: letters, digits, '.' and '-', the rest '-'.
func slug(s string) string {
	b := []byte(strings.ToLower(s))
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			b[i] = '-'
		}
	}
	return string(b)
}

// referenceLanding is the Reference's own page: each of its parts, the
// API, the schema and the commands, under a heading where it has more than
// one, and each group of a part as a tile linking to its first page. A
// group that is a node's, as a service's, shows the first sentence of its
// prose; a group that gathers pages, as Errors or Bindings, names the
// first of them. A group whose pages sit below a page already listed, as a
// schema package's kinds below the Schema landing, is named on that page's
// tile instead.
func (s *Site) referenceLanding(c *Ctx) error {
	type tile struct {
		part, title string
		first       *Page
		names       []string
	}
	var tiles []*tile
	byPage := map[*Page]*tile{}
	for _, g := range c.Page.Area.Groups {
		first := g.Head
		var pages []*Page
		for _, ps := range [][]*Page{g.Pages, g.Types, g.Errors} {
			pages = append(pages, ps...)
		}
		if first == nil && len(pages) > 0 {
			first = pages[0]
		}
		if first == nil {
			continue
		}
		if first.Parent != nil && byPage[first.Parent] != nil {
			if g.Title != "" {
				t := byPage[first.Parent]
				t.names = append(t.names, g.Title)
			}
			continue
		}
		t := &tile{part: g.Part, title: g.Title, first: first}
		if t.title == "" {
			t.title = first.Title
		}
		if t.title != first.Title {
			for _, q := range pages {
				t.names = append(t.names, q.Title)
			}
		}
		byPage[first] = t
		tiles = append(tiles, t)
	}
	part, open := "", false
	for _, t := range tiles {
		if !open || t.part != part {
			if open {
				c.W(`</div>`)
			}
			if t.part != "" {
				c.Heading(c.Level+1, "part-"+slug(t.part), t.part, "")
			}
			c.W(`<div class="tiles reference-parts">`)
			part, open = t.part, true
		}
		c.W(`<a class="tile" href="`, attr(s.href(t.first.File)), `"><span class="tile-title">`, s.ownIcon(t.first.Node), esc(t.title), `</span>`)
		text := ""
		if len(t.names) > 0 {
			names := t.names
			if len(names) > 4 {
				names = append(append([]string(nil), names[:4]...), "…")
			}
			text = esc(strings.Join(names, ", "))
		} else if t.first.Node != nil {
			text = firstSentence(inlineParagraph(s.proseHTML(t.first.Node)))
		}
		if text != "" {
			c.W(`<span class="tile-text">`, text, `</span>`)
		}
		c.W(`</a>`)
	}
	if open {
		c.W(`</div>`)
	}
	return nil
}
