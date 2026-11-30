package docs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// opSrc is an api with every part an op page shows: parameters in each
// location, a cross-cutting annotation, errors from the op, its api and
// the errors that extend one, and streams.
const opSrc = `import("std/schema@1", "std/types@2", "std/http@2", "std/ws@2")

limits: package(version = "1.0") {
  rate_limit(per_minute: Int): annotation(on = [types.api, types.op])
  idempotent: annotation(on = [types.op])
}

Refund: type { id: String }
Event: type { id: String }

StoreError: error(400) {
  title = "refused by {store}"
  store: String
}

NotFound: error(StoreError, 404) {
  title = "No such {refund} in {store}"
  refund: String
}

Conflict: error(StoreError, 409) {}

Invalid: error(422) {}

@limits.rate_limit(per_minute = 60)
@throws(Invalid)
refunds: service {
  @limits.idempotent
  @throws(StoreError)
  create(id: String, dry?: Bool, key: String, refund: Refund): call(Refund)

  watch(id: String): call(Stream(Event))

  note(id: String, body: String): call(Refund)

  chat(messages: Stream(Event)): call(Stream(Event))

  ping(): call
}

refunds_http: http.binding(refunds, base_path = "/v1") {
  create = post("/refunds/:id", id = path(), dry = query(), key = header("Idempotency-Key"), refund = body())
  watch = get("/refunds/:id/events", id = path())
  note = put("/refunds/:id/note", id = path(), body = query())
  ping = post("/ping")
}

refunds_ws: ws.socket(refunds) {
  chat = message(path = "/chat")
}

live: service {
  talk(messages: Stream(Event)): call(Stream(Event))
  hear(): call(Stream(Event))
}

live_ws: ws.socket(live, path = "/live") {
  talk = message(path = "/live/talk")
  hear = message()
}
`

func TestOpPageParts(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(opSrc), 0o644); err != nil {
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
		"refunds.create.html": {
			`<span class="base">/v1</span>/refunds/:id`, // the api's base path before the op's
			"Path parameters", "Query parameters", "Headers", "Body", // a group per location
			"Idempotency-Key",          // a header by its name
			"Rate limit", "per_minute", // the api's cross-cutting annotation
			"Idempotent", "@idempotent", // the op's, with no arguments
			`<code class="status err">400</code>`, // an error and those that extend it, by status
			`<code class="status err">404</code>`,
			`<code class="status err">409</code>`,
			`<code class="status err">422</code>`, // the api's @throws
			`<code class="status ok">200</code>`,  // the success response
		},
		"refunds.note.html":  {"Query parameters"}, // a parameter named body is just a parameter
		"refunds.watch.html": {"Messages", "Server to client", "Server-sent events"},
		"refunds.chat.html":  {"Client to server", "Server to client", "WebSocket messages"},
	} {
		h := page(file)
		for _, want := range wants {
			if !strings.Contains(h, want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
	}
	if h := page("refunds.ping.html"); !strings.Contains(h, `<code class="status ok">204</code></div></div>`) {
		t.Error("a call without a result doesn't answer 204 with no body")
	}
	if h := page("live.talk.html"); !strings.Contains(h, `<code class="path">/live/talk</code>`) {
		t.Error("an op's own socket doesn't replace its api's")
	}
	if h := page("live.hear.html"); !strings.Contains(h, `<code class="path">/live</code>`) {
		t.Error("an op without @ws doesn't open its api's socket")
	}
	if h := page("refunds.note.html"); strings.Contains(h, `id="refunds.note.body"`) {
		t.Error("a scalar parameter named body is shown as the request body")
	}
	// The service page's types list names its errors by their code names,
	// as its types.
	types := page("refunds.html")
	if i := strings.Index(types, `<ul class="refs api-types">`); i < 0 {
		t.Error("the service page lists no types")
	} else {
		list := types[i : i+strings.Index(types[i:], `</ul>`)]
		for _, want := range []string{`<code class="t">Refund</code>`, `<code class="t">StoreError</code>`, `<code class="t">Invalid</code>`} {
			if !strings.Contains(list, want) {
				t.Errorf("the service page's types list lacks %s:\n%s", want, list)
			}
		}
		if strings.Contains(list, `Store error`) {
			t.Errorf("the service page's types list shows an error's display name:\n%s", list)
		}
	}
}

// An error of a data model gets a page in the reference beside the types:
// its id, its status with its text, the error it extends and its title as
// facts, and its members with the inherited ones, marked by where they
// come from.
func TestErrorPage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(opSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	s := site(t, filepath.Join(dir, "index.heron"))
	p := s.PageByFile("NotFound.html")
	if p == nil {
		t.Fatal("no page for NotFound")
	}
	h, err := s.RenderPage(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<code class="err-code">NotFound</code>`,
		`<code class="status-code">404</code> NotFound`,
		`>StoreError</code></a>`,
		`No such <span class="ph">‹refund›</span>`,
		`<code class="fname">refund</code>`,
		`<code class="fname">store</code>`,
		`<span class="from">`,
	} {
		if !strings.Contains(h, want) {
			t.Errorf("the error page lacks %q", want)
		}
	}
}
