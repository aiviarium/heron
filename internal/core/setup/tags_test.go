package setup

import (
	"context"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/resolve"
)

// lsRemote answers git ls-remote --tags with the tags given, each name a
// commit of its own.
func lsRemote(tags ...string) Git {
	return func(_ context.Context, _ string, args ...string) ([]byte, error) {
		var b strings.Builder
		for _, t := range tags {
			b.WriteString("c-" + t + "\trefs/tags/" + t + "\n")
		}
		return []byte(b.String()), nil
	}
}

func TestResolveTagPrefersTheFoldersOwnTags(t *testing.T) {
	git := lsRemote("v0.6.0", "v0.9.0", "heron/spec/v0.7.0", "heron/spec/v0.7.1",
		"heron/spec/v1.0.0", "heron/docs/v0.8.0", "heron/specx/v0.9.9")
	cases := []struct {
		path, ref string
		major     int
		want      string
	}{
		{"heron/spec", "", 0, "heron/spec/v0.7.1"},
		{"heron/spec", "", 1, "heron/spec/v1.0.0"},
		{"heron/spec", "v0.7.0", 0, "heron/spec/v0.7.0"},
		// A plain tag is still found by name.
		{"heron/spec", "v0.6.0", 0, "v0.6.0"},
		{"heron/docs", "", 0, "heron/docs/v0.8.0"},
		// A folder with no tags of its own takes the plain ones.
		{"authoring/spec", "", 0, "v0.9.0"},
		{"", "", 0, "v0.9.0"},
	}
	for _, c := range cases {
		g := resolve.GitImport{URL: "https://example.com/specs", Path: c.path, Ref: c.ref, Major: c.major}
		tag, commit, err := resolveTag(context.Background(), t.TempDir(), g, git)
		if err != nil {
			t.Errorf("%s@%s v%d: %v", c.path, c.ref, c.major, err)
			continue
		}
		if tag != c.want || commit != "c-"+c.want {
			t.Errorf("%s@%s v%d: got %s (%s), want %s", c.path, c.ref, c.major, tag, commit, c.want)
		}
	}
}

func TestFolderVersion(t *testing.T) {
	if v := folderVersion("heron/spec", "heron/spec/v0.7.0"); v != "v0.7.0" {
		t.Errorf("got %s", v)
	}
	if v := folderVersion("heron/spec", "v0.6.0"); v != "v0.6.0" {
		t.Errorf("got %s", v)
	}
}
