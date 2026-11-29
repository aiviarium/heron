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

func loadTree(t *testing.T, file string) (*check.Result, string) {
	t.Helper()
	id, err := resolve.Canonical(file)
	if err != nil {
		t.Fatal(err)
	}
	res := check.NewSession().Check(id)
	if res.Diags.HasErrors() {
		t.Fatalf("%s doesn't check: %v", file, res.Diags)
	}
	return res, filepath.Dir(file)
}

// The docs block's loaders run when the site is generated: the versions
// the switch offers and the releases page come from the tree's own funcs.
func TestLoaders(t *testing.T) {
	t.Setenv("HERON_CONFIG_DIR", t.TempDir())
	t.Setenv("HERON_ALLOW", "")
	res, _ := loadTree(t, splitEntry)
	out := t.TempDir()
	l, warns, err := RunLoaders(context.Background(), res.Tree, res.Checker, registry.New(), out)
	if err != nil || len(warns) > 0 {
		t.Fatalf("%v %v", err, warns)
	}
	if strings.Join(l.Versions, ",") != "1.2.0,1.1.0" || len(l.Releases) != 2 || l.Releases[0].Date != "2026-11-20" {
		t.Fatalf("loaded %+v", l)
	}
	s := New(res.Tree, res.Checker, Options{Versions: l.Versions, Releases: l.Releases})
	p := s.PageByFile("_releases.html")
	if p == nil {
		t.Fatal("no releases page")
	}
	html, err := s.RenderPage(p)
	if err != nil {
		t.Fatal(err)
	}
	mustHave(t, "releases", html, `id="release-1.2.0"`, "<p>Adds returns.</p><p>The return window is 30 days.</p>", `<option value="1.1.0">`)
	if got := CachedLoaded(res.Tree); len(got.Releases) != 2 {
		t.Errorf("the result wasn't kept: %+v", got)
	}
	os.RemoveAll(filepath.Join(filepath.Dir(splitEntry), ".heron"))
}

const failingLoader = `import = ["std/types@1", "std/docs@1", "std/process@1"]

shell_versions: func(List(String)) do {
  let p = run("sh", args = ["-c", "echo 9.9"])
  return [p.stdout]
}

docs {
  versions = shell_versions
}
`

// A loader reaches only what the person running heron allowed, and when it
// fails the last result kept is used, with a warning.
func TestLoaderFailureUsesTheLastResult(t *testing.T) {
	t.Setenv("HERON_CONFIG_DIR", t.TempDir())
	t.Setenv("HERON_ALLOW", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "index.heron")
	if err := os.WriteFile(file, []byte(failingLoader), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := loadTree(t, file)
	_, _, err := RunLoaders(context.Background(), res.Tree, res.Checker, registry.New(), dir)
	if err == nil || !strings.Contains(err.Error(), "not allowed: run:sh") {
		t.Fatalf("no grant and nothing kept: %v", err)
	}
	if err := writeLoaded(filepath.Join(dir, loadersCache), Loaded{Versions: []string{"1.0"}, HasVersions: true}); err != nil {
		t.Fatal(err)
	}
	l, warns, err := RunLoaders(context.Background(), res.Tree, res.Checker, registry.New(), dir)
	if err != nil || len(warns) != 1 || !strings.Contains(warns[0], "the last result is used") || strings.Join(l.Versions, ",") != "1.0" {
		t.Fatalf("kept result: %+v %v %v", l, warns, err)
	}
	t.Setenv("HERON_ALLOW", "run:sh")
	l, warns, err = RunLoaders(context.Background(), res.Tree, res.Checker, registry.New(), dir)
	if err != nil || len(warns) != 0 || len(l.Versions) != 1 || strings.TrimSpace(l.Versions[0]) != "9.9" {
		t.Fatalf("granted: %+v %v %v", l, warns, err)
	}
}
