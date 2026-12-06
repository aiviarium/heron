// Package linkcheck checks the links of a generated docs site.
package linkcheck

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

var (
	redirectRe = regexp.MustCompile(`<meta http-equiv="refresh" content="0; url=([^"]*)">`)
	schemeRe   = regexp.MustCompile(`^[a-z]+:`)
)

// Check reads every .html file under dir (a generated docs site), and returns one line per
// link to a page or anchor the site doesn't have, as "<page>: link to missing page <href>" or
// "<page>: link to missing anchor <href>", sorted.
func Check(dir string) ([]string, error) {
	files := map[string][]byte{}
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && d.Name() == "_assets" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".html") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[rel] = b
		names = append(names, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)

	// Under clean URLs each flat file name redirects to its page's folder.
	redirects := map[string]string{}
	for _, f := range names {
		head := files[f]
		if len(head) > 600 {
			head = head[:600]
		}
		if m := redirectRe.FindSubmatch(head); m != nil {
			redirects[f] = strings.ReplaceAll(string(m[1]), "&amp;", "&")
		}
	}

	pageSet := map[string]bool{}
	ids := map[string]map[string]bool{}
	links := map[string][]string{}
	for _, f := range names {
		if _, ok := redirects[f]; ok {
			continue
		}
		pageSet[f] = true
		ids[f] = map[string]bool{}
		links[f], err = read(files[f], ids[f])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
	}

	var problems []string
	for _, f := range names {
		if !pageSet[f] {
			continue
		}
		for _, href := range links[f] {
			if schemeRe.MatchString(href) {
				continue
			}
			file, frag := href, ""
			if i := strings.Index(href, "#"); i >= 0 {
				file, frag = href[:i], href[i+1:]
			}
			target := resolve(f, file)
			if strings.Contains(target, "_assets/") {
				continue
			}
			if !pageSet[target] {
				problems = append(problems, fmt.Sprintf("%s: link to missing page %s", f, href))
				continue
			}
			if frag == "" {
				continue
			}
			name, err := url.PathUnescape(frag)
			if err != nil {
				name = frag
			}
			if !ids[target][name] {
				problems = append(problems, fmt.Sprintf("%s: link to missing anchor %s", f, href))
			}
		}
	}
	for f, to := range redirects {
		if !pageSet[resolve(f, to)] {
			problems = append(problems, fmt.Sprintf("%s: link to missing page %s", f, to))
		}
	}
	sort.Strings(problems)
	return problems, nil
}

// resolve is the page file a relative link from f leads to.
func resolve(f, file string) string {
	if file == "" {
		return f
	}
	t := path.Clean(path.Join(path.Dir(f), file))
	if strings.HasSuffix(file, "/") || t == "." {
		return path.Join(t, "index.html")
	}
	return t
}

// read returns the hrefs of the anchors in b, and adds every id to ids.
func read(b []byte, ids map[string]bool) ([]string, error) {
	doc, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var links []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "id" {
					ids[a.Val] = true
					break
				}
			}
			if n.Data == "a" {
				for _, a := range n.Attr {
					if a.Key == "href" {
						links = append(links, a.Val)
						break
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return links, nil
}
