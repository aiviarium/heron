package docs

import (
	"context"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/gen"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

const parcelsEntry = "../../../examples/parcels/index.heron"

func parcelPages(t *testing.T) map[string]string {
	t.Helper()
	_, f := lensFiles(t, parcelsEntry)
	return f
}

// An op bound to HTTP, gRPC, Connect and JSON-RPC is one page: a switch,
// each binding's header, messages and errors, and its examples per binding.
func TestBindingSwitch(t *testing.T) {
	f := parcelPages(t)
	h := f["parcels.get_parcel.html"]
	mustHave(t, "get_parcel", h,
		`data-island="bindings"`,
		`data-binding-tab="http">HTTP</button>`, `data-binding-tab="grpc">gRPC</button>`, `data-binding-tab="connect">Connect</button>`, `data-binding-tab="jsonrpc">JSON-RPC</button>`,
		`<div class="binding" data-binding="http">`, `<div class="binding" data-binding="grpc" hidden>`,
		// gRPC: the path, the signature with its messages linked, the kind.
		`<code class="path">/acme.parcels.v1.ParcelsService/GetParcel</code>`,
		`<span class="tk-kw">rpc</span> <span class="tk-name">GetParcel</span>`,
		`href="#parcels.get_parcel.grpc.request"`, `<span class="rpc-kind kind-unary"`,
		// The messages, by field number, with JSON names on gRPC.
		`<span class="fnum" title="Field number">1</span> <code class="fname">id</code>`,
		`<code class="fname">parcel</code> <code class="t"><a class="ref code-ref ref-type" href="Parcel.html"`,
		// Metadata from the HTTP header, and as a header over Connect.
		`<code class="fname">tenant</code>`, `<code class="fname">Tenant</code>`,
		// Errors keyed by each binding's code.
		`<code class="status err">NOT_FOUND</code>`, `<code class="status err">not_found</code> <code class="status-code">404</code>`, `<code class="status err">-32004</code>`,
		// The facts a method adds, once.
		`<dt>Idempotency</dt><dd><code>NO_SIDE_EFFECTS</code></dd>`,
		// The JSON-RPC header.
		`<span class="method m-json-rpc">JSON-RPC</span><code class="path">parcels.get</code>`,
	)
	if strings.Count(h, `class="binding-switch"`) != 1 || strings.Count(h, `<div class="prose">`) > strings.Count(f["parcels.get_parcel.html"], `<div class="prose">`) {
		t.Error("the contract's prose is shown once")
	}
	// The idempotency level is a fact of the gRPC and Connect parts alone.
	httpPart := regexp.MustCompile(`(?s)<div class="binding" data-binding="http">.*?<div class="binding"`).FindString(h)
	if strings.Count(h, `<dt>Idempotency</dt>`) != 2 || strings.Contains(httpPart, `<dt>Idempotency</dt>`) {
		t.Error("the idempotency level shows in the gRPC and Connect parts alone")
	}
	// The outline lists each binding's headings, the hidden ones hidden,
	// and the binding picked last is applied before the page paints.
	mustHave(t, "outline", h, `<li class="l2" data-binding="grpc" hidden><a href="#parcels.get_parcel.grpc.request">`,
		`<li class="l2" data-binding="http"><a href="#parcels.get_parcel.params.path">`, `localStorage.getItem("heron-binding")`)
	// The examples per binding: calls in each protocol's forms.
	mustHave(t, "get_parcel examples", h,
		`data-binding="grpc" hidden>`, `data-lang="grpcurl"`, `data-lang="bufcurl"`,
		`<span class="tk-kw">grpcurl</span>`, `parcels.example.com:443 acme.parcels.v1.ParcelsService/GetParcel`,
		`-H &#39;tenant: acme&#39;`,
		`buf</span> curl --protocol grpc --schema .heron/proto`,
		`curl</span> --get &#34;https://parcels.example.com/acme.parcels.v1.ParcelsService/GetParcel&#34;`, // GET for no side effects
		`createConnectTransport`, `client.getParcel(`,
		`&#34;method&#34;`, `parcels.get`, `&#34;jsonrpc&#34;`, // the envelope
		`<code class="status err">NOT_FOUND</code></div>`, `type.googleapis.com/acme.parcels.v1.ParcelNotFound`, // a thrown error as a status
		`&#34;not_found&#34;`,                           // Connect's error body
		`https://parcels.example.com/v1/parcels/p_1042`, // the server URL in place of $BASE_URL
	)
	// Try it: Connect and JSON-RPC over HTTP, never gRPC.
	data := regexp.MustCompile(`<script type="application/json" class="tryit-data">(.*?)</script>`).FindAllStringSubmatch(h, -1)
	protocols := map[string]bool{}
	for _, d := range data {
		var v map[string]any
		json.Unmarshal([]byte(d[1]), &v)
		if p, ok := v["protocol"].(string); ok {
			protocols[p] = true
			if v["server"] != "https://parcels.example.com" {
				t.Errorf("Try it's server: %v", v["server"])
			}
		}
	}
	if !protocols["connect"] || !protocols["jsonrpc"] || protocols["grpc"] {
		t.Errorf("Try it for %v", protocols)
	}
}

// A streaming method shows its messages by direction and an example as
// the ordered messages each side sends; Try it only where a browser can.
func TestStreamingMethods(t *testing.T) {
	f := parcelPages(t)
	nav := f["parcels.navigate.html"]
	mustHave(t, "navigate", nav,
		`<span class="tk-kw">stream</span> <a href="#parcels.navigate.grpc.request"`,
		`<span class="rpc-kind kind-bidi"`, `Bidirectional streaming`,
		`<span class="label">Client to server</span> <code>stream NavigateRequest</code>`,
		`<ol class="rpc-seq">`, `Turn right onto Querstraße`, `The locker is on your left`,
		`-d @ parcels.example.com:443`, `createGrpcTransport`, `async function* requests()`,
		`<code class="status err">UNAVAILABLE</code>`,
		`A browser can&#39;t stream from the client`,
	)
	mustNotHave(t, "navigate", nav, `data-binding="http"`)
	watch := f["parcels.watch_parcel.html"]
	mustHave(t, "watch_parcel", watch, `<span class="rpc-kind kind-server"`, `<dt>Time limit</dt><dd><code>10m</code></dd>`,
		`application/connect+json`, `printf &#39;\x00\x00\x00\x00\x0f%s&#39;`, `client.watchParcel(`, `"stream":true`)
}

// The service page: its name, protocols and servers, and its methods by
// streaming kind, each with its signature; the navigation lists them with
// their kinds, and an HTTP index only the ops with a route.
func TestServicePage(t *testing.T) {
	f := parcelPages(t)
	h := f["parcels.html"]
	mustHave(t, "parcels", h,
		`<dt>Service</dt><dd><code class="rpc-service">acme.parcels.v1.ParcelsService</code>`,
		`<span class="rpc-protocol">gRPC</span> <span class="rpc-protocol">gRPC-Web</span> <span class="rpc-protocol">Connect</span>`,
		`<dt>Servers</dt><dd><code>https://parcels.example.com</code></dd>`,
		`<p class="rpc-group-head">Unary</p>`, `<p class="rpc-group-head">Server streaming</p>`, `<p class="rpc-group-head">Client streaming</p>`, `<p class="rpc-group-head">Bidirectional streaming</p>`,
		`Navigate(<span class="tk-kw">stream</span> NavigateRequest) <span class="tk-kw">returns</span> (<span class="tk-kw">stream</span> NavigateResponse)`,
		`<p class="rpc-group-head">parcels</p>`, // the JSON-RPC index, by namespace
	)
	idx := regexp.MustCompile(`(?s)<div class="binding" data-binding="http".*?</table>`).FindString(h)
	mustHave(t, "the HTTP index", idx, `/parcels/:id`)
	mustNotHave(t, "the HTTP index", idx, `Upload scans`, `Navigate`)
	nav := regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(h)
	mustHave(t, "nav", nav, `<span class="m m-bidi" data-m-grpc="BIDI" data-m-connect="BIDI" data-m-sparrow="BIDI">BIDI</span>`, `<span class="m m-clt"`,
		`<span class="m m-get" data-m-http="GET" data-m-grpc="RPC" data-m-connect="RPC" data-m-jsonrpc="RPC" data-m-sparrow="RPC">GET</span>`)
	// Each binding's facts in its part, each a label and its value, and
	// the servers for every binding; a group's methods carry no badge.
	httpPart := regexp.MustCompile(`(?s)<div class="binding" data-binding="http">.*?</table>`).FindString(h)
	grpcPart := regexp.MustCompile(`(?s)<div class="binding" data-binding="grpc" hidden>.*?</div></div>`).FindString(h)
	mustHave(t, "the HTTP facts", httpPart, `<dl class="facts api-facts"><div class="fact"><dt>Base path</dt>`, `<dt>Wire format</dt>`)
	mustNotHave(t, "the HTTP facts", httpPart, `<dt>Service</dt>`)
	mustHave(t, "the gRPC facts", grpcPart, `<dt>Service</dt>`, `<dt>Protocols</dt>`)
	mustNotHave(t, "the gRPC facts", grpcPart, `Base path`, `Wire format`, `rpc-kind`)
	if i, j := strings.Index(h, `<dt>Servers</dt>`), strings.Index(h, `class="binding-switch"`); i < 0 || i > j {
		t.Error("the servers are a fact of every binding, before the switch")
	}
}

// The Sparrow binding: an op's method in its facet, with its id, shape,
// flags, input and output with their TypeIds and tags, and errors by core
// code or sigil; the api's facet, version, service, ids and facet hash; and
// the methods by shape on the api page.
func TestSparrowBinding(t *testing.T) {
	f := parcelPages(t)
	h := f["parcels.get_parcel.html"]
	mustHave(t, "get_parcel", h,
		`data-binding-tab="sparrow">Sparrow</button>`, `<div class="binding" data-binding="sparrow" hidden>`,
		`<span class="method m-sparrow">Sparrow</span><code class="path">acme.parcels/getParcel</code>`,
		`<span class="tk-num">0</span> <span class="tk-name">getParcel</span>`, `href="#parcels.get_parcel.sparrow.input"`,
		`<dt>Facet</dt><dd><a class="ref" href="parcels_sparrow.html"><code>acme.parcels</code></a> <span class="mark">Facet id <code>16</code></span></dd></div><div class="fact"><dt>Method id</dt><dd><code>0</code></dd></div><div class="fact"><dt>Flags</dt><dd><code>idempotent</code></dd>`,
		`<span class="fnum" title="Tag">1</span> <code class="fname">tenant</code> <code class="t"><span class="tk-type">string</span></code> <span class="mark">optional</span>`,
		`<code class="status err" title="Core code">not_found</code> <code class="status-code">5</code>`,
	)
	mustHave(t, "create_label", f["parcels.create_label.html"], `<code class="status err" title="Sigil">InvalidAddress</code> <code class="status-code">68</code>`)
	nav := f["parcels.navigate.html"]
	mustHave(t, "navigate", nav, `<span class="tk-kw">stream</span> <a href="#parcels.navigate.sparrow.input"`, `<code>input_end</code> <code>output_end</code>`)
	api := f["parcels.html"]
	mustHave(t, "parcels", api,
		`data-binding-tab="sparrow">Sparrow</button>`,
		`<dt>Facet</dt><dd><a class="ref" href="parcels_sparrow.html"><code class="rpc-service">acme.parcels</code></a>`, `<dt>Version</dt><dd><code>1.0.0</code></dd>`,
		`<dt>Service</dt><dd><code>Parcels</code> <span class="mark">Service id <code>0</code></span></dd>`, `<dt>Facet hash</dt><dd><code class="rpc-hash" title="01`,
		`<code class="rpc-sig-line">4 navigate(stream&lt;Position&gt;) <span class="tk-kw">returns</span> (stream&lt;Instruction&gt;)</code>`,
	)
}

// A Sparrow method's examples are calls of Sparrow's TS session over its
// WebSocket binding, by facet and Service.method name, with what each
// answers: the result, a stream's items in order, or the SparrowError's
// status, message and details; and no Try it.
func TestSparrowExamples(t *testing.T) {
	f := parcelPages(t)
	aside := func(page string) string {
		h := f[page]
		i := strings.Index(h, `data-island="examples" data-binding="sparrow"`)
		if i < 0 {
			t.Fatalf("%s: no Sparrow examples", page)
		}
		h = h[i:]
		if j := strings.Index(h, "</aside>"); j > 0 {
			h = h[:j]
		}
		return html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(h, ""))
	}
	get := aside("parcels.get_parcel.html")
	mustHave(t, "get_parcel", get,
		`import { connectWebSocket } from "@aiviarium/sparrow/websocket";`,
		`await Session.connect(await connectWebSocket("wss://parcels.example.com"))`,
		`await session.call("acme.parcels", "Parcels.getParcel", {`, `"variant": "locker"`,
		`"status": "not_found"`, `"type": 75`,
	)
	// The facet's gateway: curl, the HTTP status, and Try it.
	mustHave(t, "get_parcel", get,
		`curl -X POST "https://parcels.example.com/sparrow/call/acme.parcels/getParcel"`,
		`-H "Content-Type: application/json"`, `HTTP 404`, `Try it`, `"path":"/sparrow/call/acme.parcels/getParcel"`,
	)
	mustHave(t, "navigate", aside("parcels.navigate.html"), `application/x-ndjson`, `--data-binary`, ` -N`)
	mustHave(t, "watch_parcel", aside("parcels.watch_parcel.html"), `for await (const item of session.stream("acme.parcels", "Parcels.watchParcel", {`, "Server to client")
	mustHave(t, "upload_scans", aside("parcels.upload_scans.html"), "async function* items() {", `await session.call("acme.parcels", "Parcels.uploadScans", items());`)
}

// A message's type page shows its .proto definition and its JSON form
// beside its declaration.
func TestMessageTypePage(t *testing.T) {
	f := parcelPages(t)
	h := f["Parcel.html"]
	mustHave(t, "Parcel", h,
		`<div class="type-forms" data-island="tabs">`, `>Protobuf</button>`, `>JSON</button>`,
		`acme/parcels/v1/parcels.proto`,
		`<span class="tk-kw">reserved</span> <span class="tk-num">4</span>`,
		`<span class="tk-kw">optional</span> <span class="tk-type">Destination</span> destination <span class="tk-punct">=</span> <span class="tk-num">5</span>`,
		`&#34;weightGrams&#34;`,
	)
	mustHave(t, "an enum", f["ParcelStatus.html"], `PARCEL_STATUS_UNSPECIFIED`, `&#34;PARCEL_STATUS_LABELLED&#34;`)
	mustNotHave(t, "a type no service reaches", f["Locker.html"]+f["Address.html"], "never")
}

// Each api's types follow its ops in the navigation, so an HTTP api's and
// an RPC service's never share a group.
func TestTypesByAPI(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.heron"), []byte(`import("std/types@2", "std/apis@2", "std/http@2", "std/jsonrpc@2")

cbor_codec: apis.encoding(media = "application/cbor")

web: service {
  a(): call(A)
}

web_http: http.binding(web, base_path = "/api") {
  a = get("/a")
}

wire: service {
  call(p: P): call(R)
}

wire_rpc: jsonrpc.binding<all_calls>(wire, framing = length_prefixed, encoding = cbor_codec) {
  call = method(p = params())
}

A: type { x: String }
P: type { y: String }
R: type { z: String }
`), 0o644)
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	nav := regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(f["web.a.html"])
	// Each api's types right after its ops, in its own group, as a Types
	// row that opens, closed unless the page is one of them.
	webTypes := strings.Index(nav, `<details class="nav-types"`)
	wireTypes := strings.LastIndex(nav, `<details class="nav-types"`)
	if webTypes < 0 || webTypes == wireTypes || !(strings.Index(nav, `web.a.html`) < webTypes && webTypes < strings.Index(nav, `wire.call.html`) && strings.Index(nav, `wire.call.html`) < wireTypes) {
		t.Errorf("each api's types follow its ops:\n%s", nav)
	}
	if !(strings.Index(nav, `A.html`) < strings.Index(nav, `wire.call.html`) && strings.Index(nav, `P.html`) > wireTypes) {
		t.Errorf("types under the api that names them:\n%s", nav)
	}
	if strings.Contains(nav, `Types of`) {
		t.Errorf("a repeated Types of heading:\n%s", nav)
	}
	onType := regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(f["A.html"])
	if !strings.Contains(onType, `<details class="nav-types" data-key="types:A.html" open>`) {
		t.Errorf("a type's page doesn't open its api's Types:\n%s", onType)
	}
	mustHave(t, "wire", f["wire.html"], `<dt>Framing</dt><dd>length-prefixed frames</dd>`, `<dt>Encoding</dt><dd>CBOR, without the jsonrpc member</dd>`)
	mustHave(t, "call", f["wire.call.html"], `one record as the whole of params`, `data-lang="raw"`, `length <span class="tk-num">`)
}

// heron generate proto, openrpc and sparrow write the description each tool reads,
// on request alone.
func TestRPCGenerators(t *testing.T) {
	id, _ := resolve.Canonical(parcelsEntry)
	res := check.NewSession().Check(id)
	if res.Diags.HasErrors() {
		t.Fatal(res.Diags)
	}
	r := registry.New()
	Register(r)
	dir := t.TempDir()
	if _, err := gen.Run(context.Background(), r, &gen.Input{Tree: res.Tree, Checker: res.Checker, Dir: dir}, []string{"proto", "openrpc", "sparrow"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"acme.parcels.sparrow", "acme.parcels.json", "schema.sparrow", "schema.json"} {
		if _, err := os.Stat(filepath.Join(dir, ".heron/sparrow", name)); err != nil {
			t.Errorf("sparrow: %v", err)
		}
	}
	src, err := os.ReadFile(filepath.Join(dir, ".heron/proto/acme/parcels/v1/parcels.proto"))
	if err != nil || !strings.Contains(string(src), "service ParcelsService {") {
		t.Fatalf("proto: %v\n%s", err, src)
	}
	if _, err := os.Stat(filepath.Join(dir, ".heron/proto/buf.yaml")); err != nil {
		t.Error("no buf.yaml")
	}
	b, err := os.ReadFile(filepath.Join(dir, ".heron/openrpc/parcels.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OpenRPC string `json:"openrpc"`
		Servers []struct{ URL string }
		Methods []struct {
			Name           string
			ParamStructure string
			Params         []struct {
				Name     string
				Required bool
			}
			Result *struct{ Name string }
			Errors []struct {
				Code    int
				Message string
			}
			Examples []struct{ Name string }
		}
		Components struct {
			Schemas map[string]any
		}
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenRPC != "1.3.2" || len(doc.Servers) != 1 || len(doc.Methods) != 1 {
		t.Fatalf("doc: %+v", doc)
	}
	me := doc.Methods[0]
	if me.Name != "parcels.get" || me.ParamStructure != "by-name" || len(me.Params) != 2 || !me.Params[0].Required || me.Params[1].Required || me.Result == nil {
		t.Errorf("method: %+v", me)
	}
	if len(me.Errors) != 1 || me.Errors[0].Code != -32004 || len(me.Examples) != 1 {
		t.Errorf("errors and examples: %+v", me)
	}
	if doc.Components.Schemas["Parcel"] == nil {
		t.Error("no Parcel schema")
	}
	// Run with no targets, neither is written.
	dir2 := t.TempDir()
	gen.Run(context.Background(), r, &gen.Input{Tree: res.Tree, Checker: res.Checker, Dir: dir2}, nil)
	if _, err := os.Stat(filepath.Join(dir2, ".heron/proto")); err == nil {
		t.Error("proto ran without being asked for")
	}
	if _, err := os.Stat(filepath.Join(dir2, ".heron/sparrow")); err == nil {
		t.Error("sparrow ran without being asked for")
	}
}

// A binding's json.keys(camel) names its JSON-RPC params and their fields
// in lower camel case, and json.key one member, in the docs and in the
// OpenRPC document.
func TestJSONRPCNames(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.heron"), []byte(`import("std/types@2", "std/jsonrpc@2", "std/json@1")

ls: service {
  hover(p: HoverParams): call(Hover) {
    over_a_name: example {
      p = HoverParams(text_document = "file:///a.heron", line_number = 3)
      returns = Hover(contents = "A name")
    }
  }
  did_close(text_document: String): notification
}

ls_rpc: jsonrpc.binding<all_calls>(ls, framing = content_length) {
  json.keys(camel)
  json.key(HoverParams.line_number, "line")
  hover = method("textDocument/hover", p = params())
  did_close = notification("textDocument/didClose")
}

HoverParams: type {
  text_document: String
  line_number: Int
}

Hover: type { contents: String }
`), 0o644)
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	h := f["ls.hover.html"]
	mustHave(t, "hover", h, `<code class="fname">textDocument</code>`, `&#34;textDocument&#34;`, `&#34;line&#34;`, `Content-Length</span>`)
	mustNotHave(t, "hover", h, `&#34;text_document&#34;`)
	mustHave(t, "did_close", f["ls.did_close.html"], `<code class="fname">textDocument</code>`, `Notification`)
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	res := check.NewSession().Check(id)
	doc := string(OpenRPC(res.Tree, res.Checker)["ls.json"])
	for _, want := range []string{`"name": "textDocument"`, `"name": "line"`, `"value": "file:///a.heron"`, `"contents"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("OpenRPC lacks %s:\n%s", want, doc)
		}
	}
}

// The API reference lists the apis by the count of their ops, the highest
// first, and apis with equal counts as declared.
func TestAPIsBySize(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.heron"), []byte(`import("std/types@2", "std/http@2")

small: service {
  a(): call(String)
}

small_http: http.binding(small, base_path = "/small") {
  a = get("/a")
}

big: service {
  b(): call(String)
  c(): call(String)
}

big_http: http.binding(big, base_path = "/big") {
  b = get("/b")
  c = get("/c")
}

also: service {
  d(): call(String)
}

also_http: http.binding(also, base_path = "/also") {
  d = get("/d")
}
`), 0o644)
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	nav := regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(f["big.b.html"])
	b, s, a := strings.Index(nav, `>Big<`), strings.Index(nav, `>Small<`), strings.Index(nav, `>Also<`)
	if b < 0 || s < 0 || a < 0 || !(b < s && s < a) {
		t.Errorf("the apis aren't by size, then as declared:\n%s", nav)
	}
}

// A call's page lists the bindings that expose it.
func TestCallBindingsListed(t *testing.T) {
	f := parcelPages(t)
	mustHave(t, "get_parcel", f["parcels.get_parcel.html"], `<dt>Bindings</dt><dd><a class="ref" href="parcels_http.html"><code>parcels_http</code></a> <span class="mark"><code>http.binding</code></span>, <a class="ref" href="parcels_grpc.html"><code>parcels_grpc</code></a> <span class="mark"><code>proto.service</code></span>, <a class="ref" href="parcels_rpc.html"><code>parcels_rpc</code></a> <span class="mark"><code>jsonrpc.binding</code></span>, <a class="ref" href="parcels_sparrow.html"><code>parcels_sparrow</code></a> <span class="mark"><code>sparrow.facet</code></span></dd>`)
	mustHave(t, "navigate", f["parcels.navigate.html"], `<dt>Bindings</dt><dd><a class="ref" href="parcels_grpc.html"><code>parcels_grpc</code></a> <span class="mark"><code>proto.service</code></span>, <a class="ref" href="parcels_sparrow.html"><code>parcels_sparrow</code></a> <span class="mark"><code>sparrow.facet</code></span></dd>`)
}

// A Sparrow facet has a page of its own: its facts, each service with its
// methods by id, name and flags, the types by id with their tombstones,
// the sigils and error codes, and the gateway's curl examples. Every other
// binding has a page with its kind, its service and its entries, and the
// Reference lists them all under Bindings.
func TestBindingPages(t *testing.T) {
	f := parcelPages(t)
	facet := mainOf(f["parcels_sparrow.html"])
	mustHave(t, "facet", facet,
		`<code class="rpc-service">acme.parcels</code>`, `<code>sparrow.facet</code>`,
		`<dt>Version</dt><dd><code>1.0.0</code></dd>`, `<dt>Case</dt><dd><code>camel</code></dd>`,
		`<dt>HTTP gateway</dt><dd><code class="path">/sparrow/call</code></dd>`,
		`id="parcels_sparrow.service.Parcels"`,
		`<a class="ref" href="parcels.get_parcel.html"><code>getParcel</code></a>`,
		`<code>idempotent</code>`, `<code>shared</code>`,
		`<del><code>`, `volumeCm3?</code></del>`,
		`id="parcels_sparrow.sigils"`, `id="parcels_sparrow.codes"`,
		`id="parcels_sparrow.gateway"`, `<span>Parcels.getParcel</span>`)
	http := mainOf(f["parcels_http.html"])
	mustHave(t, "http binding", http,
		`<dt>Binding</dt><dd><code>http.binding</code></dd>`,
		`<dt>Contract</dt><dd><a class="ref" href="parcels.html">`,
		`<code>get_parcel = get(&#34;/parcels/:id&#34;, tenant = header(&#34;Tenant&#34;))</code>`)
	grpc := mainOf(f["parcels_grpc.html"])
	mustHave(t, "grpc binding", grpc, `<dt>Flags</dt><dd><code>all_calls</code></dd>`)
	nav := regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(f["parcels.get_parcel.html"])
	mustHave(t, "nav", nav, `<div class="label">Bindings</div>`, `href="parcels_http.html"`, `href="parcels_grpc.html"`, `href="parcels_rpc.html"`, `href="parcels_sparrow.html"`, `<span class="t">acme.parcels</span>`,
		`<a class="label" href="parcels.html"`)
}

// Each service lists the types only it names and the errors only its
// calls throw; the types more than one service names go under Types; an
// error at a package's top level is part of the reference; an alias has
// a page; a format heads a group of the types its body declares, under its
// display name.
func TestReferenceGroups(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.heron"), []byte(`import("std/schema@1", "std/types@2", "std/apis@2", "std/cbor@1")

shop: package(version = "1.0") {
  Item: type {
    name: String
  }

  Items = List(Item)

  Order: type {
    items: Items
  }

  Stock: type {
    count: Int
  }

  orders: service {
    @throws(OutOfStock)
    place(order: Order): call(Order)
    stock(): call(Stock)
  }

  stores: service {
    list(): call(Stock)
  }

  OutOfStock: error(409) {
    title = "Out of stock."
  }

  order_file: format(cbor.codec, Archive) {
    Archive: type {
      orders: List(Order)
    }
  }
}
`), 0o644)
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	nav := regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`).FindString(f["shop.orders.html"])
	types := regexp.MustCompile(`(?s)data-key="types:shop\.Item\.html".*?</details>`).FindString(nav)
	mustHave(t, "orders' types", types, `href="shop.Item.html"`, `href="shop.Items.html"`, `href="shop.Order.html"`)
	mustNotHave(t, "orders' types", types, `href="shop.Stock.html"`)
	mustHave(t, "orders' errors", nav, `data-key="errors:shop.OutOfStock.html"`)
	mustHave(t, "shared types", nav, `<div class="label">Types</div><ul class="nav"><li><a href="shop.Stock.html"`)
	mustHave(t, "format group", nav, `<a class="label" href="shop.order_file.html"`, `Order file</a>`, `href="shop.order_file.Archive.html"`)
	mustHave(t, "alias page", f["shop.Items.html"], `<span class="tk-type">Items</span> <span class="tk-punct">=</span> <span class="tk-type">List</span><span class="tk-punct">(</span><a class="ref code-ref ref-type" href="shop.Item.html"`)
}

// A site whose subject is an imported package reads that package's
// services, bindings and formats, as a project's docs present its spec.
func TestSubjectContracts(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "spec"), 0o755)
	os.MkdirAll(filepath.Join(dir, "docs"), 0o755)
	os.WriteFile(filepath.Join(dir, "spec", "index.heron"), []byte(`import("std/schema@1", "std/types@2", "std/apis@2", "std/http@2", "std/json@1", "std/cbor@1")

shop: package(version = "1.0") {
  Item: type {
    name: String
  }

  items: service {
    get(id: String): call(Item)
  }

  items_http: http.binding(items, encodings = [json.codec]) {
    get = get("/items/:id")
  }

  item_file: format(cbor.codec, Item)
}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "docs", "index.heron"), []byte(`import("std/schema@1", "std/doc@1", "std/site@1", "../spec/")

site {
  subject = shop
}
`), 0o644)
	_, f := lensFiles(t, filepath.Join(dir, "docs", "index.heron"))
	mustHave(t, "call page", f["shop.items.get.html"], `<dt>Bindings</dt><dd><a class="ref" href="shop.items_http.html"><code>items_http</code></a>`)
	mustHave(t, "format page", f["shop.item_file.html"], `id="shop.item_file.cddl"`)
	mustHave(t, "binding page", f["shop.items_http.html"], `<dt>Binding</dt><dd><code>http.binding</code></dd>`)
}

// A call's JSON-RPC errors show each error's prose under its code, title
// and data, as the HTTP responses do.
func TestJSONRPCErrorProse(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.heron"), []byte(`import("std/types@2", "std/jsonrpc@2")

files: service {
  @throws(NoFile)
  source(request: SourceParams): call(String)
}

SourceParams: type { uri: String }

files_rpc: jsonrpc.binding<all_calls>(files, framing = content_length) {
  source = method("files/source", request = params())
  code(NoFile, -32602)
}

NoFile: error(404, id = "files.NO_FILE") {
  title = "no file {uri}"
  uri: String
  | Returned when the URI names no file.
}
`), 0o644)
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	h := f["files.source.html"]
	i := strings.Index(h, `<div class="responses rpc-errors">`)
	if i < 0 {
		t.Fatalf("source shows no JSON-RPC errors:\n%s", h)
	}
	mustHave(t, "source", h[i:], `<code class="status err">-32602</code>`, `Returned when the URI names no file.`)
}
