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
