package linkcheck

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCheck(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name: "a small site",
			files: map[string]string{
				"index.html": `<!doctype html><html><body>
<h1 id="top">Home</h1>
<a href="good.html">good</a>
<a href="missing.html">missing page</a>
<a href="good.html#there">good anchor</a>
<a href="good.html#nope">missing anchor</a>
<a href="https://example.com/">scheme</a>
<a href="#top">fragment only</a>
<a href="good.html#caf%C3%A9">percent-encoded</a>
<a href="_assets/theme.css">asset</a>
<a href="guide/">folder</a>
<a href="guide/#topic">folder anchor</a>
</body></html>`,
				"good.html": `<h2 id="there">There</h2><p id="café">Café</p>`,
				// A clean-URL site keeps a flat file that redirects to the page's folder.
				"guide.html":        `<meta http-equiv="refresh" content="0; url=guide/"><a href="guide/">guide</a>`,
				"guide/index.html":  `<h2 id="topic">Topic</h2>`,
				"_assets/theme.css": `body {}`,
			},
			want: []string{
				`index.html: link to missing anchor good.html#nope`,
				`index.html: link to missing page missing.html`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tt.files {
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := Check(dir)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Check() = %q, want %q", got, tt.want)
			}
		})
	}
}
