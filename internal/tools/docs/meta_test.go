package docs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func publishingTree(t *testing.T, extra string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	for p, src := range map[string]string{
		"spec/index.heron": subjectSpec,
		"docs/index.heron": strings.Replace(subjectDocs, "subject = shop", "subject = shop\n  urls = \"clean\"\n  lenses = [user, contributor]"+extra, 1),
		"docs/learn.heron": subjectLearn,
		"docs/card.png":    "png",
	} {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, f := lensFiles(t, filepath.Join(dir, "docs/index.heron"))
	return f
}

// Every page carries a description and Open Graph properties; with a
// site URL, a canonical link to the default lens's copy, and the site a
// sitemap of the canonical pages and a robots.txt.
func TestPublishing(t *testing.T) {
	f := publishingTree(t, "\n  url = \"https://example.com/shop\"\n  image = \"./card.png\"")
	mustHave(t, "checkout", f["checkout/index.html"],
		`<meta name="description" content="How a shopper pays for an order.">`,
		`<meta property="og:type" content="article">`,
		`<meta property="og:site_name" content="Shop">`,
		`<link rel="canonical" href="https://example.com/shop/checkout/">`,
		`<meta property="og:image" content="https://example.com/shop/_assets/card.png">`,
		`<meta name="twitter:card" content="summary_large_image">`)
	mustHave(t, "home", f["index.html"], `<meta property="og:type" content="website">`, `content="The shop sells to shoppers and takes their payment."`)
	mustHave(t, "contributor", f["contributor/checkout/index.html"], `<link rel="canonical" href="https://example.com/shop/checkout/">`)
	sm := f["sitemap.xml"]
	mustHave(t, "sitemap", sm, `<loc>https://example.com/shop/</loc>`, `<loc>https://example.com/shop/checkout/</loc>`)
	if strings.Contains(sm, "contributor/checkout/") {
		t.Errorf("the sitemap lists a page whose canonical copy is the default lens's")
	}
	mustHave(t, "robots", f["robots.txt"], "Sitemap: https://example.com/shop/sitemap.xml")
	mustHave(t, "image", f["_assets/card.png"], "png")
	mustHave(t, "redirect", f["shop.checkout.html"], `<meta name="robots" content="noindex">`)
}

func TestPublishingWithoutURL(t *testing.T) {
	f := publishingTree(t, "")
	page := f["checkout/index.html"]
	mustHave(t, "checkout", page, `<meta property="og:title"`, `<meta name="twitter:card" content="summary">`)
	for _, bad := range []string{`rel="canonical"`, `og:url`, `og:image`} {
		if strings.Contains(page, bad) {
			t.Errorf("a site without a url writes %s", bad)
		}
	}
	if _, ok := f["sitemap.xml"]; ok {
		t.Errorf("a site without a url writes sitemap.xml")
	}
}
