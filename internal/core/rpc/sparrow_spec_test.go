package rpc_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/fixtures"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/rpc"
	schema "github.com/aiviarium/heron/internal/core/rpc/sparrowschema"
)

// The ported Sparrow spec, sparrow/spec beside heron/spec in the specs
// checkout $HERON_SPECS_DIR names: its hub-admin interface hashes to the
// hash of Sparrow's vectors at the version it ports (sparrow-d5c3f07), its sparrow.web interface is facet 1 as
// sparrowschema defines it, and its StatusCode enum is the table
// sparrowschema and std/sparrow carry.
func TestSparrowSpecPort(t *testing.T) {
	if os.Getenv(fixtures.SpecDirEnv) == "" {
		t.Skipf("$%s isn't set", fixtures.SpecDirEnv)
	}
	dir, err := fixtures.SpecDir(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(dir, "..", "..", "sparrow", "spec", "index.heron")
	if _, err := os.Stat(entry); err != nil {
		t.Skipf("no Sparrow spec beside %s", dir)
	}
	id, _ := resolve.Canonical(entry)
	res := check.NewSession().Check(id)
	if res.Diags.HasErrors() {
		t.Fatalf("the Sparrow spec doesn't check:\n%s", diags(res))
	}
	m := rpc.Build(res.Tree, res.Checker)

	wantIface, _ := adminHashesAt(t, "sparrow-d5c3f07")
	admin := m.SparrowInterfaceByName("sparrow.hub.admin")
	if admin == nil || admin.HashHex() != wantIface {
		t.Errorf("the hub-admin interface: %v, want hash %s", admin, wantIface)
	}

	web := m.SparrowInterfaceByName(schema.WebFacetName)
	if web == nil || web.IfaceDef == nil {
		t.Fatal("no sparrow.web interface")
	}
	d := web.IfaceDef
	f := &schema.Facet{ID: schema.WebFacetID, Name: d.Name, Version: d.Version, Types: d.Types, Services: d.Services, Sigils: d.Sigils, Retired: []schema.Retired{}}
	if h, err := f.Hash(); err != nil || !bytes.Equal(h, schema.WebFacetHash()) {
		t.Errorf("sparrow.web as a facet hashes to %x, want %x (%v)", h, schema.WebFacetHash(), err)
	}

	spec := codeEnum(res.Tree, "", "StatusCode")
	_, sres := build(t, map[string]string{"index.heron": shead})
	std := codeEnum(sres.Tree, "std/sparrow", "Code")
	if len(spec) != len(schema.StatusCodes) || len(std) != len(spec) {
		t.Fatalf("codes: the spec has %d, std/sparrow %d, sparrowschema %d", len(spec), len(std), len(schema.StatusCodes))
	}
	for _, c := range schema.StatusCodes {
		if v, ok := spec[c.Name]; !ok || v != c.Code {
			t.Errorf("%s: the spec has %d (%v), sparrowschema %d", c.Name, v, ok, c.Code)
		}
		if std[c.Name] != spec[c.Name] {
			t.Errorf("%s: std/sparrow has %d, the spec %d", c.Name, std[c.Name], spec[c.Name])
		}
	}
}
