package docs

import "testing"

const splitEntry = "../../../examples/split/shop/docs/index.heron"

// A docs tree kept apart from the spec it imports documents that spec
// where its docs block declares an area on it: the spec's sections get
// pages in the area, the docs tree's links reach them, and the imported
// package's terms are in the glossary.
func TestImportedArea(t *testing.T) {
	_, f := lensFiles(t, splitEntry)
	for _, p := range []string{"index.html", "start.html", "shop.checkout.html", "shop.returns.html"} {
		if f[p] == "" {
			t.Fatalf("no %s among %d files", p, len(f))
		}
	}
	mustHave(t, "start", f["start.html"], `href="shop.checkout.html"`, `href="shop.returns.html"`)
	mustHave(t, "checkout", f["shop.checkout.html"], "see the order", `aria-current="page"`)
	mustHave(t, "tabs", tabsRe.FindString(f["shop.checkout.html"]), `>Shop</a>`)
	mustHave(t, "glossary", f["_glossary.html"], "The sum of an order")
	// A rule written as an element in the imported package's prose is a
	// node of its own there too, rendered as one, not as inline text.
	mustHave(t, "returns", f["shop.returns.html"], `id="shop.returns.refund_paid"`)
	mustNotHave(t, "returns", f["shop.returns.html"], `class="tag tag-rule"`)
}
