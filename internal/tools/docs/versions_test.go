package docs

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The released builds under v/ are listed newest first, by their numbers
// and with a pre-release before its release, not by their text.
func TestReleasedVersionsNewestFirst(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"0.9.0", "0.10.0", "0.10.0-rc.1", "0.6.0", "1.0.0"} {
		if err := os.MkdirAll(filepath.Join(dir, "v", v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "v", "notes.txt"), nil, 0o644)
	got := releasedVersions(dir)
	want := []string{"1.0.0", "0.10.0", "0.10.0-rc.1", "0.9.0", "0.6.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
