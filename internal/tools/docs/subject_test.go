package docs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const subjectSpec = `import = ["std/schema@1", "std/doc@1", "std/site@1"]

@display("Shop")
shop: package(version = "1.0.0", sealed = true) {
  | The shop sells to shoppers and takes their payment.

  shopper: actor {{ Someone who buys from the shop. }}

  sell: goal {{ Shoppers pay for what they order. }}

  checkout: feature(sell, shopper) {
    | How a shopper pays for an order.

    total_shown: rule(shopper) {
      must {{ see the order's total before paying }}
    }
  }

  cli: section {
    | The shop's commands.
  }
}
`

const subjectDocs = `import = ["std/schema@1", "std/doc@1", "std/site@1", "../spec/"]

shop_docs: package(version = "1.0.0") {
  include = ["./learn.heron"]
  | The pages for people who use the shop.
}

site {
  subject = shop
  area(shop_docs.learn)
}
`

const subjectLearn = `learn: section {
  | Start here, then read [checkout](#shop.checkout).
}
`

// A docs tree whose docs block names the spec it imports as its subject
// presents that spec as its product: the site's title, home page and
// features are the spec's, its pages no area holds are the Docs area's,
// and its agent export starts at the spec, the docs tree's pages after.
func TestSiteSubject(t *testing.T) {
	dir := t.TempDir()
	for p, src := range map[string]string{
		"spec/index.heron": subjectSpec,
		"docs/index.heron": subjectDocs,
		"docs/learn.heron": subjectLearn,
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
	mustHave(t, "home", f["index.html"], "<title>Shop", "The shop sells to shoppers")
	mustHave(t, "features", f["_features.html"], `href="shop.checkout.html"`)
	if f["shop.cli.html"] == "" {
		t.Errorf("the subject's section has no page")
	}
	mustHave(t, "tabs", tabsRe.FindString(f["index.html"]), `>Learn</a>`)
	files := agentFiles(t, filepath.Join(dir, "docs/index.heron"), AgentOptions{})
	mustHave(t, "llms.txt", string(files[1].Content), "# Shop", "Checkout", "Learn")
}

// A column no row fills is left out of a table, its heading and col with
// it; a column one row fills stays.
func TestDropEmptyColumns(t *testing.T) {
	in := `<table><colgroup><col class="a"><col class="b"><col class="c"></colgroup><thead><tr><th>A</th><th>B</th><th>C</th></tr></thead>` +
		`<tbody><tr><td>1</td><td></td><td> </td></tr><tr><td>2</td><td><span></span></td><td>x</td></tr></tbody></table>`
	got := dropEmptyColumns(in)
	want := `<table><colgroup><col class="a"><col class="c"></colgroup><thead><tr><th>A</th><th>C</th></tr></thead>` +
		`<tbody><tr><td>1</td><td> </td></tr><tr><td>2</td><td>x</td></tr></tbody></table>`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	spanned := strings.Replace(in, "<th>A</th>", `<th colspan="1">A</th>`, 1)
	if dropEmptyColumns(spanned) != spanned {
		t.Errorf("a table with a spanning cell changed")
	}
}

// With clean URLs each page is a folder's index.html named by its node's
// path without the package, linked by the folder and relative to it; the
// flat file name redirects there.
func TestCleanURLs(t *testing.T) {
	dir := t.TempDir()
	for p, src := range map[string]string{
		"spec/index.heron": subjectSpec,
		"docs/index.heron": strings.Replace(subjectDocs, "subject = shop", "subject = shop\n  urls = \"clean\"", 1),
		"docs/learn.heron": subjectLearn,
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
	page := f["checkout/index.html"]
	if page == "" {
		t.Fatalf("no checkout/index.html")
	}
	mustHave(t, "checkout", page, `href="../_assets/`, `href="../learn/"`, `href="../"`, `data-root="../"`)
	mustHave(t, "home", f["index.html"], `href="checkout/"`, `href="features/"`)
	mustHave(t, "redirect", f["shop.checkout.html"], `url=checkout/`)
	if strings.Contains(page, `.html"`) {
		t.Errorf("a clean page links a .html file")
	}
}
