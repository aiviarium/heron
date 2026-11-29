package docs

import (
	"regexp"
	"strings"

	"github.com/aiviarium/heron/internal/core/resolve"
)

// With clean URLs a page is a folder's index.html, linked by the folder,
// as language/apis/, and named by its node's path without the package it's
// in. Pages are written as if at the lens's root; each is then relinked
// from the folder it's in. The flat file names stay as redirects, so links
// to them keep working.

// Clean URLs are "clean"; "files", the default, keeps one flat .html file
// per page, which works opened from disk.
const (
	URLsFiles = "files"
	URLsClean = "clean"
)

func (s *Site) cleanURLs() bool {
	u := s.Opts.URLs
	if u == "" {
		u = s.Config.URLs
	}
	return u == URLsClean && s.Opts.Href == nil
}

// assignSlugs names each page's folder.
func (s *Site) assignSlugs() {
	s.slugs = map[string]string{}
	if !s.cleanURLs() {
		return
	}
	taken := map[string]bool{}
	for _, p := range s.Pages {
		slug := s.slugOf(p)
		if taken[slug] {
			slug = slugText(strings.TrimSuffix(p.File, ".html"))
		}
		taken[slug] = true
		s.slugs[p.File] = slug
	}
}

func (s *Site) slugOf(p *Page) string {
	flat := strings.TrimSuffix(p.File, ".html")
	if flat == "index" {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(flat, "_"), ".")
	if p.Node != nil && !strings.HasPrefix(flat, "_") && len(parts) > 1 {
		top := p.Node
		for top.Parent != nil && top.Parent.Parent != nil {
			top = top.Parent
		}
		if resolve.IsPackageNode(top) {
			parts = parts[1:]
		}
	}
	for i, x := range parts {
		parts[i] = slugText(x)
	}
	return strings.Join(parts, "/")
}

func slugText(s string) string {
	return strings.ToLower(strings.NewReplacer("_", "-", ".", "-").Replace(strings.TrimPrefix(s, "_")))
}

// pageLink is the link to a page file from the lens's root.
func (s *Site) pageLink(file string) string {
	slug, ok := s.slugs[file]
	if !ok {
		return file
	}
	if slug == "" {
		return "./"
	}
	return slug + "/"
}

// outPath is where a page file is written in the lens's folder.
func (s *Site) outPath(file string) string {
	slug, ok := s.slugs[file]
	if !ok || slug == "" {
		return file
	}
	return slug + "/index.html"
}

// rootRel is the path from a page up to the lens's root.
func (s *Site) rootRel(file string) string {
	slug := s.slugs[file]
	if slug == "" {
		return ""
	}
	return strings.Repeat("../", strings.Count(slug, "/")+1)
}

var relRefRe = regexp.MustCompile(`\b(href|src)="([^"]*)"`)
var schemeRe = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.-]*:|#|/)`)

// relink makes the relative links and sources of a page written as if at
// the lens's root relative to the folder it's in.
func relink(h, up string) string {
	if up == "" {
		return h
	}
	return relRefRe.ReplaceAllStringFunc(h, func(m string) string {
		sub := relRefRe.FindStringSubmatch(m)
		if schemeRe.MatchString(sub[2]) {
			return m
		}
		return sub[1] + `="` + up + strings.TrimPrefix(sub[2], "./") + `"`
	})
}

// redirect is the page left at a flat file name, leading to its folder.
func redirect(to string) []byte {
	to = attr(to)
	return []byte(`<!doctype html><meta charset="utf-8"><meta name="robots" content="noindex"><link rel="canonical" href="` + to + `"><meta http-equiv="refresh" content="0; url=` + to + `"><script>location.replace("` + to + `"+location.hash)</script><a href="` + to + `">` + to + `</a>`)
}
