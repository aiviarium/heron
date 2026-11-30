package bind_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/bind"
	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/httpneg"
	"github.com/aiviarium/heron/internal/core/resolve"
)

const reportsTree = `import("std/types@2", "std/http@2", "std/json@1", "std/cbor@1")

reports: service {
  @throws(ReportNotFound)
  get_report(id: String): call(Report)

  @throws(ReportNotFound)
  render_report_markdown(id: String): call(String)

  @throws(ReportNotFound)
  export_report_pdf(id: String): call(Bytes)

  create_report(draft: Draft): call(Created)

  import_report(text: String): call(Report)

  delete_report(id: String): call

  log_view(id: String): notification
}

Report: type { id: String }
Draft: type { title: String }
Created: type {
  location: String
  report: Report
}

ReportNotFound: error(404) {
  title = "No report has the id {id}."
  id: String
}

reports_http: http.binding(reports, base_path = "/v1", encodings = [json.codec, cbor.codec]) {
  server("https://reports.example.com")

  get_report             = get("/reports/:id")
  render_report_markdown = get("/reports/:id", produces = "text/markdown")
  export_report_pdf      = get("/reports/:id", produces = "application/pdf")

  create_report = post("/reports", status = 201) {
    returns(location = header("Location"), report = body())
  }
  import_report = post("/reports", accepts = ["text/markdown", "text/plain"], status = 201, text = body())

  delete_report = delete("/reports/:id")
  log_view      = post("/reports/:id/views")
}
`

func checkSrc(t *testing.T, src string) *check.Result {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "index.heron")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	id, _ := resolve.Canonical(p)
	return check.NewSession().Check(id)
}

func TestHTTPRoutes(t *testing.T) {
	res := checkSrc(t, reportsTree)
	if res.Diags.HasErrors() {
		t.Fatalf("reports doesn't check: %v", res.Diags)
	}
	set := bind.All(res.Tree, res.Checker)
	b := set.Transport("http")[0]
	var out strings.Builder
	for _, g := range b.HTTPRoutes(res.Checker) {
		fmt.Fprintf(&out, "%s negotiated=%v req=%q res=%q\n", g.Key, g.Negotiated(), g.RequestTypes(), g.ResponseTypes())
		for _, r := range g.Routes {
			var ps []string
			for _, p := range r.Params {
				ps = append(ps, p.Name+":"+p.In+p.Header)
			}
			var rs []string
			for _, x := range r.Returns {
				rs = append(rs, x.Member+":"+x.In+x.Header)
			}
			fmt.Fprintf(&out, "  %s %d produces=%q own=%v accepts=%q own=%v %v %v\n", r.Entry.Name, r.Status, r.Produces, r.OwnProduces, r.Accepts, r.OwnAccepts, ps, rs)
		}
	}
	got := out.String()
	for _, want := range []string{
		`GET /v1/reports/: negotiated=true req=[""] res=["application/json" "application/cbor" "text/markdown" "application/pdf"]`,
		`get_report 200 produces=["application/json" "application/cbor"] own=false accepts=[] own=false [id:path] []`,
		`render_report_markdown 200 produces=["text/markdown"] own=true`,
		`POST /v1/reports negotiated=true req=["application/json" "application/cbor" "text/markdown" "text/plain"] res=["application/json" "application/cbor"]`,
		`create_report 201 produces=["application/json" "application/cbor"] own=false accepts=["application/json" "application/cbor"] own=false [draft:body] [location:headerLocation report:body]`,
		`import_report 201 produces=["application/json" "application/cbor"] own=false accepts=["text/markdown" "text/plain"] own=true [text:body] []`,
		`delete_report 204 produces=[] own=false accepts=[] own=false [id:path] []`,
		`log_view 202 produces=[] own=false accepts=[] own=false [id:path] []`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	g := b.HTTPRoutes(res.Checker)[1]
	if r := g.Cell("text/plain", "application/json"); r == nil || r.Entry.Name != "import_report" {
		t.Errorf("the cell text/plain × application/json isn't import_report: %v", r)
	}
	if r := g.Cell("text/csv", "application/json"); r != nil {
		t.Errorf("a media type nothing takes has a cell: %s", r.Entry.Name)
	}
}

func TestHTTPChecks(t *testing.T) {
	for _, tc := range []struct {
		from, to, want string
		also           []string // a second replacement, from and to
	}{
		// no_guessed_location
		{`import_report = post("/reports", accepts = ["text/markdown", "text/plain"], status = 201, text = body())`, `import_report = post("/reports/import", status = 201)`, "import_report binds text nowhere: place it with path(), query(), header() or body()", nil},
		{`create_report(draft: Draft)`, `create_report(draft: Draft, other: Draft)`, "create_report binds draft nowhere", nil},
		{`create_report = post("/reports", status = 201)`, `create_report = post("/reports", status = 201, draft = body(), other = body())`, "create_report sends draft and other as the body", []string{`create_report(draft: Draft)`, `create_report(draft: Draft, other: Draft)`}},
		// route_names_params
		{`delete_report = delete("/reports/:id")`, `delete_report = delete("/reports/:key", id = query())`, "the route of delete_report names :key, which isn't a parameter of the call", nil},
		{`log_view      = post("/reports/:id/views")`, `log_view      = post("/views", id = path())`, "log_view places id in the path, and its route doesn't name :id", nil},
		// no body, no accepts
		{`delete_report = delete("/reports/:id")`, `delete_report = delete("/reports/:id", accepts = ["text/plain"])`, "delete_report has accepts, and its call sends no body", nil},
		// grouping
		{`delete_report = delete("/reports/:id")`, `delete_report = get("/reports/:id")`, "get_report and delete_report are both GET /v1/reports/:id: give one of them accepts or produces", nil},
		// no overlap
		{`accepts = ["text/markdown", "text/plain"]`, `accepts = ["text/plain", "application/json"]`, "two entries on POST /v1/reports take application/json and answer application/json: create_report and import_report", nil},
		// one default
		{`export_report_pdf      = get("/reports/:id", produces = "application/pdf")`, `export_report_pdf      = get("/reports/:id", produces = "application/json")`, "two entries on GET /v1/reports/:id take a request without a body and answer application/json: get_report and export_report_pdf", nil},
		// same request apart from the body
		{`render_report_markdown(id: String)`, `render_report_markdown(id: String, theme: String)`, "render_report_markdown binds theme nowhere", nil},
		{`render_report_markdown = get("/reports/:id", produces = "text/markdown")`, `render_report_markdown = get("/reports/:id", produces = "text/markdown", theme = query())`, "", nil},
		// returns(…)
		{`returns(location = header("Location"), report = body())`, `returns(place = header("Location"), report = body())`, "place isn't a member of Created, the result of create_report", nil},
		{`returns(location = header("Location"), report = body())`, `returns(location = body(), report = body())`, "places location and report in the body", nil},
		{`returns(location = header("Location"), report = body())`, `returns(location = query(), report = body())`, "returns(…) places location with query", nil},
		// status
		{`delete_report = delete("/reports/:id")`, `delete_report = delete("/reports/:id", status = 1000)`, "1000 isn't an HTTP status", nil},
	} {
		if !strings.Contains(reportsTree, tc.from) {
			t.Fatalf("the tree has no %q", tc.from)
		}
		src := strings.Replace(reportsTree, tc.from, tc.to, 1)
		if len(tc.also) == 2 {
			src = strings.Replace(src, tc.also[0], tc.also[1], 1)
		}
		if tc.want == "" {
			// A theme the markdown rendering takes alone: different requests.
			src = strings.Replace(src, `render_report_markdown(id: String)`, `render_report_markdown(id: String, theme: String)`, 1)
			tc.want = "the calls of GET /v1/reports/:id take different requests: render_report_markdown takes theme, and get_report doesn't; only the body may differ"
		}
		res := checkSrc(t, src)
		if !strings.Contains(fmt.Sprint(res.Diags), tc.want) {
			t.Errorf("%s: want %q, got\n%s", tc.to, tc.want, fmt.Sprint(res.Diags))
		}
	}
}

func TestNegotiationHeaders(t *testing.T) {
	src := strings.Replace(reportsTree, `  log_view(id: String): notification`, `  log_view(id: String): notification
  upload_photo(id: String, photo: Bytes, type: String): call`, 1)
	src = strings.Replace(src, `  log_view      = post("/reports/:id/views")`, `  log_view      = post("/reports/:id/views")
  upload_photo  = put("/reports/:id/photo", accepts = ["image/png", "image/jpeg"], photo = body(), type = header("Content-Type"))`, 1)
	res := checkSrc(t, src)
	if res.Diags.HasErrors() {
		t.Fatalf("doesn't check: %v", res.Diags)
	}
	b := bind.All(res.Tree, res.Checker).Transport("http")[0]
	routes := map[string]*bind.Route{}
	for _, g := range b.HTTPRoutes(res.Checker) {
		for _, r := range g.Routes {
			routes[r.Entry.Name] = r
		}
	}
	none := func(string) bool { return false }
	for _, tc := range []struct {
		entry      string
		passed     func(string) bool
		ct, accept string
	}{
		{"render_report_markdown", none, "", "text/markdown"},
		{"get_report", none, "", ""},
		{"create_report", none, "application/json", ""},
		{"import_report", none, "text/markdown", ""},
		{"upload_photo", none, "image/png", ""},
		{"upload_photo", func(p string) bool { return p == "type" }, "", ""},
	} {
		ct, accept := routes[tc.entry].NegotiationHeaders(tc.passed)
		if ct != tc.ct || accept != tc.accept {
			t.Errorf("%s: Content-Type %q Accept %q, want %q %q", tc.entry, ct, accept, tc.ct, tc.accept)
		}
	}
	// The dispatch picks the entry a call's headers name.
	g := b.HTTPRoutes(res.Checker)[0]
	offers := g.Offers()
	_, accept := routes["render_report_markdown"].NegotiationHeaders(none)
	if ch := httpneg.Choose(offers, "", accept); g.Routes[ch.Offer].Entry.Name != "render_report_markdown" {
		t.Errorf("Accept %s chose %s", accept, g.Routes[ch.Offer].Entry.Name)
	}
}
