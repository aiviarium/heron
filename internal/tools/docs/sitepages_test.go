package docs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

const orgSite = `import = ["std/schema@1", "std/doc@1", "std/site@1"]

@display("Acme")
acme: package(version = "1.0") {
  | Acme builds shops.

  @display("Welcome to Acme")
  front: home {
    tagline = "Specs and docs for every Acme project"
    | Each project's spec, with the docs built from it.

    @display("Read the news")
    read_news: action { to = news }

    @display("Source")
    source: action { href = "https://example.com/acme" }
  }

  @display("News")
  news: blog {
    | What changed.

    @display("Older")
    older: article {
      date = "2026-01-02"
      | The first post.
    }

    @display("Newer")
    newer: article {
      date = "2026-11-29"
      authors = ["Ada", "Lin"]
      | Every spec is public.
    }
  }

  @display("About")
  about: page {
    | Who builds these projects.
  }
}

site {
  subject = acme
  urls = "clean"
  url = "https://acme.example"
  mount("shop", "./shop/docs/")
}
`

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, src := range files {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func builtSite(t *testing.T, entry string) map[string]string {
	t.Helper()
	id, err := resolve.Canonical(entry)
	if err != nil {
		t.Fatal(err)
	}
	res := check.NewSession().Check(id)
	if res.Diags.HasErrors() {
		t.Fatalf("%s doesn't check: %v", entry, res.Diags)
	}
	r := registry.New()
	Register(r)
	files, _, err := buildSite(context.Background(), r, res.Tree, res.Checker, filepath.Dir(entry), t.TempDir(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		out[f.Path] = string(f.Content)
	}
	return out
}

// An organization's site: its home page, a free page, a blog with its
// articles and feed, and a project's site mounted in a folder.
func TestOrganizationSite(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"index.heron":           orgSite,
		"shop/spec/index.heron": subjectSpec,
		"shop/docs/index.heron": subjectDocs,
		"shop/docs/learn.heron": subjectLearn,
	})
	f := builtSite(t, filepath.Join(dir, "index.heron"))
	home := f["index.html"]
	mustHave(t, "home", home,
		`<p class="home-tagline">Specs and docs for every Acme project</p>`,
		`class="home-action primary" href="news/"`,
		`href="https://example.com/acme"`,
		`class="site-card" href="shop/"`, `<span class="site-card-title">Shop</span>`, `The shop sells to shoppers`,
		`<title>Welcome to Acme</title>`)
	if strings.Contains(home, "Acme builds shops.") {
		t.Errorf("the home page shows the root's prose beside its home")
	}
	news := f["news/index.html"]
	list := news[strings.Index(news, `<ul class="blog-list">`)+1:]
	if i, j := strings.Index(list, ">Newer<"), strings.Index(list, ">Older<"); i < 0 || j < 0 || i > j {
		t.Errorf("the blog doesn't list its articles newest first")
	}
	mustHave(t, "news", news, `type="application/atom+xml"`, `href="https://acme.example/news/feed.xml"`)
	mustHave(t, "article", f["news/newer/index.html"], `<p class="byline"><time datetime="2026-11-29">2026-11-29</time> · <span class="byline-authors">Ada, Lin</span></p>`, `href="https://acme.example/news/feed.xml"`)
	mustHave(t, "feed", f["news/feed.xml"], `<id>https://acme.example/news/</id>`, `<link href="https://acme.example/news/newer/"/>`, `<updated>2026-11-29T00:00:00Z</updated>`, `<summary>Every spec is public.</summary>`)
	mustHave(t, "about", f["about/index.html"], `Who builds these projects.`)
	mustHave(t, "mounted", f["shop/index.html"], `<link rel="canonical" href="https://acme.example/shop/">`)
	mustHave(t, "robots", f["robots.txt"], "Sitemap: https://acme.example/sitemap.xml\nSitemap: https://acme.example/shop/sitemap.xml\n")
	if _, ok := f["shop/sitemap.xml"]; !ok {
		t.Errorf("the mounted site has no sitemap")
	}
}

func TestMountErrors(t *testing.T) {
	dir := writeFiles(t, map[string]string{"index.heron": orgSite})
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	res := check.NewSession().Check(id)
	r := registry.New()
	Register(r)
	_, _, err := buildSite(context.Background(), r, res.Tree, res.Checker, dir, t.TempDir(), "", 0)
	if err == nil || !strings.Contains(err.Error(), "mount shop") {
		t.Fatalf("err = %v", err)
	}
}

func TestHomeAndActionChecks(t *testing.T) {
	src := `import = ["std/doc@1", "std/site@1"]

one: home {
  both: action {
    to = two
    href = "https://example.com"
  }
  neither: action {}
}

two: home {}
`
	dir := writeFiles(t, map[string]string{"index.heron": src})
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	res := check.NewSession().Check(id)
	var msgs []string
	for _, d := range res.Diags {
		msgs = append(msgs, d.Message)
	}
	got := strings.Join(msgs, "\n")
	for _, want := range []string{"two is a second home page", "an action leads to one place"} {
		if !strings.Contains(got, want) {
			t.Errorf("diagnostics lack %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "an action leads to one place"); n != 2 {
		t.Errorf("%d action errors, want 2", n)
	}
}
