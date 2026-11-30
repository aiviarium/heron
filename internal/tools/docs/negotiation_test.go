package docs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// negotiationSrc has a route negotiated by Accept, one by Content-Type,
// a result split into a header and the body, and calls without a result.
const negotiationSrc = `import("std/types@2", "std/http@2", "std/json@1", "std/cbor@1")

@throws(ReportNotFound)
reports: service {
  get_report(id: String): call(Report)

  render_report_markdown(id: String): call(String) {
    plain: example {
      id = "r_1"
      returns = "# Q3"
    }
  }

  @throws(TemplateFailed)
  render_report_html(id: String): call(String)

  create_report(draft: Draft): call(Created) {
    made: example {
      draft = Draft(title = "Q3")
      returns = Created(location = "/v1/reports/r_1", report = Report(id = "r_1"))
    }
  }

  import_report(text: String): call(Report) {
    rows: example {
      text = "title\nQ3"
      returns = Report(id = "r_2")
    }
  }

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

TemplateFailed: error(500) {
  title = "{reason}"
  reason: String
}

reports_http: http.binding(reports, base_path = "/v1", encodings = [json.codec, cbor.codec]) {
  server("https://reports.example.com")

  get_report             = get("/reports/:id")
  render_report_markdown = get("/reports/:id", produces = "text/markdown")
  render_report_html     = get("/reports/:id", produces = "text/html")

  create_report = post("/reports", status = 201) {
    returns(location = header("Location"), report = body())
  }
  import_report = post("/reports", accepts = ["text/csv"], status = 201, text = body())

  delete_report = delete("/reports/:id")
  log_view      = post("/reports/:id/views")
}
`

func TestNegotiatedRoutes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(negotiationSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	s := site(t, filepath.Join(dir, "index.heron"))
	page := func(file string) string {
		t.Helper()
		p := s.PageByFile(file)
		if p == nil {
			t.Fatalf("no page %s", file)
		}
		h, err := s.RenderPage(p)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	for file, wants := range map[string][]string{
		"reports.html": {
			`<table class="negotiation">`,
			`<th scope="col"><code>text/markdown</code></th>`,
			`<th scope="col"><code>application/cbor</code></th>`,
			`<th scope="row"><code>text/csv</code></th>`,
			`<code class="status err">406</code> <code class="t">NotAcceptable</code>`,
			`<code class="status err">415</code> <code class="t">UnsupportedMediaType</code>`,
			`<code class="status err">500</code> <code class="t">TemplateFailed</code>`, // the union of the calls' errors
		},
		"reports.render_report_markdown.html": {
			`Content negotiation`,
			`<td class="current">`,
			`<code class="status err">406</code>`,
			`-H &#34;Accept: text/markdown&#34;`,
			`"accept":"text/markdown"`,
		},
		"reports.import_report.html": {
			`<code class="status err">415</code>`,
			`<code class="status ok">201</code>`,
			`Content-Type: text/csv`,
			`"contentType":"text/csv"`,
		},
		"reports.create_report.html": {
			`<code>Location</code> from location`,
			`Content-Type: application/json`,
		},
		"reports.delete_report.html": {`<code class="status ok">204</code>`},
		"reports.log_view.html":      {`<code class="status ok">202</code>`},
	} {
		h := page(file)
		for _, want := range wants {
			if !strings.Contains(h, want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
	}
	// Each negotiated route once on the service's page.
	if h := page("reports.html"); strings.Count(h, `<table class="negotiation">`) != 2 {
		t.Errorf("the service page shows %d grids, want 2", strings.Count(h, `<table class="negotiation">`))
	}
	if h := page("reports.delete_report.html"); strings.Contains(h, "Content negotiation") {
		t.Error("a route of one entry shows a grid")
	}
}
