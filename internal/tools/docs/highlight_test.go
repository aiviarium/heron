package docs

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestHighlightLang(t *testing.T) {
	for _, c := range []struct{ lang, code, want string }{
		{"go", "func main() {\n\treturn 1 // done\n}", `<span class="tk-kw">func</span>`},
		{"go", "var s string = \"x\"", `<span class="tk-str">&#34;x&#34;</span>`},
		{"json", `{"a": 1, "b": true}`, `<span class="tk-num">1</span>`},
		{"sh", "echo hi # note", `<span class="tk-comment"># note</span>`},
		{"cddl", "msg = [kind: uint, * any] ; a message", `<span class="tk-type">uint</span>`},
		{"cddl", "msg = [kind: uint, * any] ; a message", `<span class="tk-comment">; a message</span>`},
		{"yaml", "a: 1", `<span class="tk-num">1</span>`},
	} {
		got, ok := highlightLang(c.lang, c.code)
		if !ok {
			t.Fatalf("%s: no lexer", c.lang)
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q lacks %q", c.lang, got, c.want)
		}
		if strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n</span>") {
			t.Errorf("%s: ends with a newline the code doesn't have: %q", c.lang, got)
		}
		if text := htmlUnescape(spanTag.ReplaceAllString(got, "")); text != c.code {
			t.Errorf("%s: text changed: %q", c.lang, text)
		}
	}
	for _, lang := range []string{"", "text", "no-such-language"} {
		if _, ok := highlightLang(lang, "x"); ok {
			t.Errorf("%q: highlighted", lang)
		}
	}
}

var spanTag = regexp.MustCompile(`</?span[^>]*>`)

// A generated page colours a ```go and a ```json block of a node's prose
// with Chroma's lexers, as spans of the theme's token classes, in a frame
// captioned with the language.
func TestFencedCodeOnPage(t *testing.T) {
	const tree = "import(\"std/doc@1\")\n\nguide: section {\n" +
		"  | Start a server:\n" +
		"  |\n" +
		"  | ```go\n" +
		"  | // Serve the tree.\n" +
		"  | func main() {\n" +
		"  | \tfmt.Println(\"ready\", 42)\n" +
		"  | }\n" +
		"  | ```\n" +
		"  |\n" +
		"  | It answers:\n" +
		"  |\n" +
		"  | ```json\n" +
		"  | {\"ok\": true, \"port\": 8080, \"name\": \"heron\"}\n" +
		"  | ```\n" +
		"}\n"
	dir := writeFiles(t, map[string]string{"index.heron": tree})
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	page := f["guide.html"]
	blocks := regexp.MustCompile(`(?s)<figure class="code"><figcaption class="code-title"><span>(\w+)</span>.*?<pre><code>(.*?)</code></pre></figure>`).FindAllStringSubmatch(page, -1)
	code := map[string]string{}
	for _, b := range blocks {
		code[b[1]] = b[2]
	}
	for lang, wants := range map[string][]string{
		"go": {
			`<span class="tk-comment">// Serve the tree.</span>`,
			`<span class="tk-kw">func</span>`,
			`<span class="tk-str">&#34;ready&#34;</span>`,
			`<span class="tk-num">42</span>`,
			`<span class="tk-punct">{</span>`,
		},
		"json": {
			`<span class="tk-name">&#34;ok&#34;</span>`,
			`<span class="tk-kw">true</span>`,
			`<span class="tk-num">8080</span>`,
			`<span class="tk-str">&#34;heron&#34;</span>`,
		},
	} {
		got, ok := code[lang]
		if !ok {
			t.Errorf("the page has no %s block:\n%s", lang, page)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("the %s block lacks %s:\n%s", lang, want, got)
			}
		}
	}
}
