package docs

import (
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
