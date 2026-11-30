package lint

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// migrate lints a std/types@1 tree, applies the migration's fix once and
// returns the files it leaves, with what checking them reports.
func migrate(t *testing.T, files map[string]string) (map[string]string, string) {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644)
	}
	r := registry.New()
	Register(r)
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	res := check.NewSession().Check(id)
	if res.Diags.HasErrors() {
		t.Fatalf("the std/types@1 tree doesn't check: %v", res.Diags)
	}
	var fix *diag.Fix
	for _, d := range Run(r, res) {
		if d.Code == "contract-migration" && len(d.Fixes) > 0 {
			fix = &d.Fixes[0]
			break
		}
	}
	if fix == nil {
		t.Fatal("no migration fix")
	}
	byFile := map[string][]diag.Edit{}
	for _, e := range fix.Edits {
		byFile[e.File] = append(byFile[e.File], e)
	}
	out := map[string]string{}
	for name := range files {
		p := filepath.Join(dir, name)
		b, _ := os.ReadFile(p)
		src := string(b)
		pid, _ := resolve.Canonical(p)
		es := byFile[string(pid)]
		sort.SliceStable(es, func(i, j int) bool { return es[i].Start > es[j].Start })
		for _, e := range es {
			src = src[:e.Start] + e.New + src[e.End:]
		}
		os.WriteFile(p, []byte(src), 0o644)
		out[name] = src
	}
	res = check.NewSession().Check(id)
	var b strings.Builder
	for _, d := range res.Diags {
		b.WriteString(d.Code + ": " + d.Message + "\n")
	}
	return out, b.String()
}

func TestContractMigration(t *testing.T) {
	files, diags := migrate(t, map[string]string{"index.heron": `import("std/types@1", "std/apis@1", "std/http@1", "std/proto@1", "std/jsonrpc@1", "std/sparrow@1")

@server("https://x.example.com")
@http(base_path = "/v1")
@proto("acme.x.v1")
@sparrow("acme.x", facet_id = 20)
x: api {
  @http<post>("/items/:id")
  @proto(idempotency = idempotent)
  @sparrow(id = 0, idempotent = true)
  @throws(Gone)
  put(@path id: String, @header("Tenant") tenant?: String, @body item: Item): op(Item)

  @jsonrpc("x.ping")
  @sparrow(id = 1)
  ping(): op(Null)

  @sparrow(id = 2)
  touch(): op
}

y: api {
  @jsonrpc
  log(line: String): op
}

Item: type {
  @field(1)
  @tag(0)
  name: String
}

@proto.status(NOT_FOUND)
@jsonrpc.code(-32004)
Gone: error(410) {}
`})
	if diags != "" {
		t.Fatalf("the migrated tree doesn't check:\n%s\n%s", diags, files["index.heron"])
	}
	src := files["index.heron"]
	for _, want := range []string{
		`import("std/types@2", "std/apis@2", "std/http@2", "std/proto@2", "std/jsonrpc@2", "std/sparrow@2")`,
		"x: service {",
		"put(id: String, tenant?: String, item: Item): call(Item)",
		"ping(): call\n",
		// gRPC answers it, so it stays answered.
		"touch(): call\n",
		// JSON-RPC alone: a notification today.
		"log(line: String): notification\n",
		"x_http: http.binding(x, base_path = \"/v1\") {\n  server(\"https://x.example.com\")\n\n  put = post(\"/items/:id\", id = path(), tenant = header(\"Tenant\"), item = body())\n}",
		"x_grpc: proto.service<all_calls>(x, \"acme.x.v1\") {",
		"  put = method(idempotency = idempotent)",
		"  field(Item.name, 1)",
		"  code(Gone, NOT_FOUND)",
		"x_rpc: jsonrpc.binding(x) {",
		"  ping = method(\"x.ping\")",
		"y_rpc: jsonrpc.binding(y) {\n  log = notification()\n}",
		"x_sparrow: sparrow.facet(\"acme.x\") {",
		"    put = method<idempotent>()\n    ping = method()\n    touch = method()\n",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in\n%s", want, src)
		}
	}
	if strings.Contains(src, "tag(") || strings.Contains(src, "@field") || strings.Contains(src, "@http") || strings.Contains(src, "@server") {
		t.Errorf("an annotation is left:\n%s", src)
	}
}
