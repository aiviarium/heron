package docs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/registry"
)

const shopV1 = `import = ["std/schema@1", "std/doc@1", "std/docs@1"]

shop: package(version = "1.1.0", sealed = true) {
  shopper: actor {{ Someone who buys. }}

  checkout: section {
    | How a shopper pays.

    total: term {{ The sum of an order's lines. }}

    total_shown: rule(shopper) {
      must {{ see the total before paying }}
    }

    coupons: rule(shopper) {
      may {{ enter a coupon }}
    }
  }
}
`

const shopV2 = `import = ["std/schema@1", "std/doc@1", "std/docs@1"]

shop: package(version = "1.2.0", sealed = true) {
  shopper: actor {{ Someone who buys. }}

  checkout: section {
    | How a shopper pays.

    total: term {{ The sum of an order's lines, with tax. }}

    total_shown: rule(shopper) {
      must {{ see the total before paying }}
    }
  }

  returns: section {
    | How a shopper sends an order back.

    return_window: rule(shopper) {
      may {{ return an order within 30 days }}
    }
  }
}
`

func writeIndex(t *testing.T, dir, src string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "index.heron")
	if err := os.WriteFile(f, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

// Two versions of a tree compare by node path: a node's own text changes
// it, a change below it doesn't, and a version bump changes the package.
func TestChanges(t *testing.T) {
	dir := t.TempDir()
	v1, _ := loadTree(t, writeIndex(t, filepath.Join(dir, "v1"), shopV1))
	v2, _ := loadTree(t, writeIndex(t, filepath.Join(dir, "v2"), shopV2))
	var got []string
	for _, c := range Changes(v1, v2) {
		got = append(got, c.Change+" "+c.Path)
	}
	want := "added shop.returns|added shop.returns.return_window|changed shop|changed shop.checkout.total|removed shop.checkout.coupons"
	if strings.Join(got, "|") != want {
		t.Errorf("changes:\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}
}

const releasesLoader = `import = ["std/types@1", "std/docs@1"]

shop_releases: func(List(docs.Release)) do {
  return [docs.Release(version = "1.2.0", changes = docs.changes("v1", to = "v2"))]
}

docs {
  releases = shop_releases
}
`

// A releases loader lists what each release changed with changes(…), and
// the releases page shows it, linking what still exists.
func TestReleasesFromChanges(t *testing.T) {
	t.Setenv("HERON_CONFIG_DIR", t.TempDir())
	t.Setenv("HERON_ALLOW", "")
	dir := t.TempDir()
	writeIndex(t, filepath.Join(dir, "v1"), shopV1)
	writeIndex(t, filepath.Join(dir, "v2"), shopV2)
	res, _ := loadTree(t, writeIndex(t, dir, releasesLoader))
	r := registry.New()
	registerChanges(r)
	l, warns, err := RunLoaders(context.Background(), res.Tree, res.Checker, r, dir)
	if err != nil || len(warns) > 0 {
		t.Fatalf("%v %v", err, warns)
	}
	if len(l.Releases) != 1 || len(l.Releases[0].Changes) != 5 {
		t.Fatalf("releases %+v", l.Releases)
	}
	s := New(res.Tree, res.Checker, Options{Releases: l.Releases})
	html, err := s.RenderPage(s.PageByFile("_releases.html"))
	if err != nil {
		t.Fatal(err)
	}
	mustHave(t, "releases", html, "<h3>Added</h3>", "<h3>Changed</h3>", "<h3>Removed</h3>", "<code>shop.checkout.coupons</code>")
}
