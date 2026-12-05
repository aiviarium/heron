package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/rpc"
)

// Interface documents as Rookery's and Magpie's Go builders wrote them
// come back byte for byte from the Heron the import writes: docs, enums,
// unions, tombstones, notifications, byte-stream fields, a method named by
// a reserved word, and the libraries they share, one of them named like an
// interface's own type.
func TestImportGivesBackTheDocuments(t *testing.T) {
	for _, repo := range []string{"rookery", "magpie"} {
		t.Run(repo, func(t *testing.T) { importGivesBack(t, filepath.Join("testdata", repo)) })
	}
}

func importGivesBack(t *testing.T, dir string) {
	files, err := filepath.Glob(filepath.Join(dir, "*.sparrow"))
	if err != nil || len(files) == 0 {
		t.Fatal("no testdata", err)
	}
	out := t.TempDir()
	if err := run(out, "64-127,512-", files); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "lib", "invite.heron")); filepath.Base(dir) == "rookery" && err != nil {
		t.Error("mesh's Invite, named like an interface's own, isn't in a file of its own:", err)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".sparrow")
		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			id, _ := resolve.Canonical(filepath.Join(out, name, "index.heron"))
			res := check.NewSession().Check(id)
			if res.Diags.HasErrors() {
				var sb strings.Builder
				for _, d := range res.Diags {
					sb.WriteString(d.Code + ": " + d.Message + "\n")
				}
				t.Fatalf("the tree doesn't check:\n%s", sb.String())
			}
			m := rpc.Build(res.Tree, res.Checker)
			in := m.SparrowInterfaceByName(name)
			if in == nil || in.IfaceDef == nil {
				t.Fatalf("no valid interface %s", name)
			}
			got, err := in.IfaceDef.CanonicalBytes()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("the interface's bytes differ from its document's")
			}
		})
	}
}

func TestSnakeRefusesWhatCamelLoses(t *testing.T) {
	if s, err := snake("releaseUrl"); err != nil || s != "release_url" {
		t.Errorf("releaseUrl: %q %v", s, err)
	}
	if _, err := snake("URL"); err == nil {
		t.Error("URL can't come back from snake case, and the import took it")
	}
}
