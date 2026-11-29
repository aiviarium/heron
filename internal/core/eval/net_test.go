package eval_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/eval"
)

// fakeNet answers requests from a table by URL.
type fakeNet struct {
	sent    []eval.Request
	answers map[string]eval.Response
}

func (n *fakeNet) Do(_ context.Context, r eval.Request) (eval.Response, error) {
	n.sent = append(n.sent, r)
	if a, ok := n.answers[r.URL]; ok {
		return a, nil
	}
	return eval.Response{}, errors.New("no route")
}

type denyHosts map[string]bool

func (d denyHosts) Allow(a eval.Access, target string) error {
	if a == eval.AccessNet && d[target] {
		return errors.New("not allowed: net:" + target)
	}
	return nil
}

const netSrc = `import = ["std/types@1", "std/http@1", "std/files@1", "std/csv@1"]

Row: type {
  name: String
  size: String
}

get(url: String): func(Int) do {
  return http.request(url, headers = { Authorization = "Bearer s3cret" }).status
}

post(url: String): func(String) do {
  return http.request(url, method = "post", body = "hi").body
}

failed(url: String): func(String) do {
  let r = attempt(http.request(url))
  return "${r.error.status}: ${r.error.message}"
}

jsons: func(List(String)) do {
  return files.list("data", pattern = "*.json")
}

rows(text: String): func(String) do {
  let rs = csv.decode(List(Row), text)
  return rs.get(0).size + "|" + csv.encode(rs)
}
`

func TestRequest(t *testing.T) {
	h := load(t, netSrc, nil)
	net := &fakeNet{answers: map[string]eval.Response{
		"https://example.com/a":    {Status: 200, Body: []byte("ok")},
		"https://example.com/gone": {Status: 404, Body: []byte("not here\nmore")},
	}}
	h.m.Caps.Net = net
	want(t, h.mustCall("get", map[string]eval.Value{"url": "https://example.com/a"}), int64(200))
	if got := net.sent[0]; got.Method != "GET" || got.Headers["Authorization"] != "Bearer s3cret" {
		t.Errorf("sent %+v", got)
	}
	want(t, h.mustCall("post", map[string]eval.Value{"url": "https://example.com/a"}), "ok")
	if got := net.sent[1]; got.Method != "POST" || string(got.Body) != "hi" {
		t.Errorf("sent %+v", got)
	}
	want(t, h.mustCall("failed", map[string]eval.Value{"url": "https://example.com/gone"}), "404: GET https://example.com/gone answered 404: not here")
	want(t, h.mustCall("failed", map[string]eval.Value{"url": "ftp://example.com"}), "0: ftp://example.com isn't an http or https URL")

	// A request's headers stay out of the run's events.
	for _, e := range h.events {
		if e.Kind == eval.EventCall && e.Name == "http.request" {
			if hs, ok := e.Args["headers"].(map[string]eval.Value); ok && hs["Authorization"] != "‹redacted›" {
				t.Errorf("headers recorded: %v", hs)
			}
		}
	}

	// A redirect is followed, without the credentials when it leaves the
	// host, and a host it reaches needs a grant of its own.
	net.answers["https://example.com/old"] = eval.Response{Status: 301, Headers: map[string]string{"Location": "https://other.example/new"}}
	net.answers["https://other.example/new"] = eval.Response{Status: 200, Body: []byte("moved")}
	want(t, h.mustCall("get", map[string]eval.Value{"url": "https://example.com/old"}), int64(200))
	if last := net.sent[len(net.sent)-1]; last.URL != "https://other.example/new" || last.Headers["Authorization"] != "" {
		t.Errorf("redirected %+v", last)
	}
	h.m.Permit = denyHosts{"other.example": true}
	want(t, h.mustCall("failed", map[string]eval.Value{"url": "https://example.com/old"}), "0: not allowed: net:other.example")
	sent := len(net.sent)

	h.m.Permit = denyHosts{"example.com": true}
	want(t, h.mustCall("failed", map[string]eval.Value{"url": "https://example.com/a"}), "0: not allowed: net:example.com")
	if len(net.sent) != sent {
		t.Errorf("a denied request was sent: %d", len(net.sent))
	}
}

func TestListAndCSV(t *testing.T) {
	h := load(t, netSrc, nil)
	h.m.Caps.Files = listFiles{h.files}
	want(t, h.mustCall("jsons", nil), []eval.Value{"a.json", "sub/c.json"})
	got := h.mustCall("rows", map[string]eval.Value{"text": "name,size\nx,1\n\"y, z\",2\n"}).(string)
	if !strings.HasPrefix(got, "1|name,size\nx,1\n\"y, z\",2\n") {
		t.Errorf("csv: %q", got)
	}
}

type listFiles struct{ *fakeFiles }

func (listFiles) List(dir string) ([]string, error) {
	if dir != "/repo/data" {
		return nil, errors.New("no folder " + dir)
	}
	return []string{"a.json", "b.txt", "sub/c.json"}, nil
}
