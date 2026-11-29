package docs

import (
	"html"
	"path/filepath"
	"strings"
)

// pageURL is a page's absolute address, or "" without a site URL.
func (s *Site) pageURL(p *Page) string {
	if s.Config.URL == "" || p == nil {
		return ""
	}
	link := strings.TrimPrefix(s.pageLink(p.File), "./")
	if link == "index.html" || strings.HasSuffix(link, "/index.html") {
		link = strings.TrimSuffix(link, "index.html")
	}
	if l := s.Opts.Lens; l != nil && l.Prefix != "" {
		link = l.Prefix + "/" + link
	}
	return s.Config.URL + link
}

// canonical is the page search engines should index for p: the same page
// in the default lens where it keeps one, else p.
func (s *Site) canonical(p *Page) (*Site, *Page) {
	if s.lenses == nil {
		return s, p
	}
	d := s.lenses.Default()
	if d == s {
		return s, p
	}
	switch {
	case p == s.Home:
		return d, d.Home
	case p.Node != nil:
		if q := d.pageOf[p.Node]; q != nil {
			return d, q
		}
	default:
		if q := d.PageByFile(p.File); q != nil {
			return d, q
		}
	}
	return s, p
}

func (s *Site) imagePath() string { return "_assets/" + filepath.Base(s.Config.Image) }

// description is a page's first sentence, or the home page's.
func (s *Site) description(p *Page) string {
	hn := s.homeOf()
	if p != s.Home || hn == nil {
		if d := plainText(s.pageSentence(p)); d != "" {
			return d
		}
	}
	if hn != nil {
		if d := plainText(firstSentence(inlineParagraph(s.proseHTML(hn)))); d != "" {
			return d
		}
	}
	if n := s.homeNode(); n != nil {
		return plainText(firstSentence(inlineParagraph(s.proseHTML(n))))
	}
	return ""
}

// headMeta is a page's description, Open Graph properties and, with a site
// URL, its canonical link.
func (s *Site) headMeta(p *Page, title string) string {
	var b strings.Builder
	meta := func(attrName, name, content string) {
		b.WriteString(`<meta ` + attrName + `="` + name + `" content="` + attr(content) + `">`)
	}
	desc := s.description(p)
	if desc != "" {
		meta("name", "description", desc)
	}
	meta("property", "og:title", title)
	if desc != "" {
		meta("property", "og:description", desc)
	}
	meta("property", "og:site_name", s.title())
	kind := "article"
	if p == s.Home {
		kind = "website"
	}
	meta("property", "og:type", kind)
	card := "summary"
	if s.Config.Image != "" {
		card = "summary_large_image"
	}
	meta("name", "twitter:card", card)
	if blog := s.blogOf(p); blog != nil {
		if d := s.lenses; d != nil {
			if u := d.Default().feedURL(blog); u != "" {
				b.WriteString(`<link rel="alternate" type="application/atom+xml" title="` + attr(displayName(s, blog)) + `" href="` + attr(u) + `">`)
			}
		} else if u := s.feedURL(blog); u != "" {
			b.WriteString(`<link rel="alternate" type="application/atom+xml" title="` + attr(displayName(s, blog)) + `" href="` + attr(u) + `">`)
		}
	}
	if s.Config.URL != "" {
		cs, cp := s.canonical(p)
		u := cs.pageURL(cp)
		b.WriteString(`<link rel="canonical" href="` + attr(u) + `">`)
		meta("property", "og:url", u)
		if s.Config.Image != "" {
			img := s.Config.URL + s.imagePath()
			meta("property", "og:image", img)
			meta("name", "twitter:image", img)
		}
	}
	return b.String()
}

// crawlFiles are the sitemap and robots.txt of a site with a URL: every
// page whose canonical link is its own.
func (l *Lenses) crawlFiles() []File {
	d := l.Default()
	if d.Config.URL == "" {
		return nil
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, s := range l.sites {
		for _, p := range s.Pages {
			if cs, cp := s.canonical(p); cs != s || cp != p {
				continue
			}
			b.WriteString("<url><loc>" + html.EscapeString(s.pageURL(p)) + "</loc></url>\n")
		}
	}
	b.WriteString("</urlset>\n")
	robots := "User-agent: *\nAllow: /\nSitemap: " + d.Config.URL + "sitemap.xml\n"
	for _, m := range d.Config.Mounts {
		robots += "Sitemap: " + d.Config.URL + m.Path + "/sitemap.xml\n"
	}
	return []File{{Path: "sitemap.xml", Content: []byte(b.String())}, {Path: "robots.txt", Content: []byte(robots)}}
}
