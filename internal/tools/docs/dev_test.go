package docs

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

const devTree = `import = ["std/schema@1", "std/doc@1", "std/site@1"]

@display("Shop")
shop: package(version = "1.0") {
  | The shop's first page.

  @display("Orders")
  orders: section {
    | How orders work.
  }
}

site {
  subject = shop
  urls = "clean"
}
`

func get(t *testing.T, url string) (int, string, http.Header) {
	t.Helper()
	c := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func TestDev(t *testing.T) {
	dir := writeFiles(t, map[string]string{"index.heron": devTree})
	r := registry.New()
	Register(r)
	id, err := resolve.Canonical(filepath.Join(dir, "index.heron"))
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	d := newDev(r, id, dir, &log)
	d.build()
	srv := httptest.NewServer(d)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.watch(ctx, 20*time.Millisecond)

	code, body, _ := get(t, srv.URL+"/")
	if code != 200 || !strings.Contains(body, "first page") || !strings.Contains(body, DevEvents) {
		t.Fatalf("home: %d\n%s\n%s", code, body, log.String())
	}
	if _, err := os.Stat(filepath.Join(dir, OutDir)); err == nil {
		t.Error("heron dev wrote the site to disk")
	}
	var section string
	for p := range d.files {
		if strings.HasSuffix(p, "/index.html") && strings.Contains(string(d.files[p]), "How orders work") {
			section = strings.TrimSuffix(p, "index.html")
		}
	}
	if section == "" {
		t.Fatal("no page for the section")
	}
	if code, _, h := get(t, srv.URL+"/"+strings.TrimSuffix(section, "/")); code != http.StatusFound || h.Get("Location") != "/"+section {
		t.Errorf("folder without slash: %d %q", code, h.Get("Location"))
	}
	if code, body, _ := get(t, srv.URL+"/"+section); code != 200 || !strings.Contains(body, "How orders work") {
		t.Errorf("section page: %d", code)
	}
	if code, _, _ := get(t, srv.URL+"/nope.html"); code != 404 {
		t.Errorf("missing file: %d", code)
	}

	res, err := http.Get(srv.URL + DevEvents)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	events := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if l := sc.Text(); strings.HasPrefix(l, "event: ") {
				events <- strings.TrimPrefix(l, "event: ")
			}
		}
	}()
	next := func() string {
		select {
		case e := <-events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event within 5s")
			return ""
		}
	}
	if e := next(); e != "build" {
		t.Fatalf("first event %q", e)
	}
	first, _ := d.state()

	write := func(src string) {
		if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Replace(devTree, "first page", "front page", 1))
	if e := next(); e != "build" {
		t.Fatalf("after an edit: %q", e)
	}
	if id, _ := d.state(); id == first {
		t.Error("the build id didn't change")
	}
	if _, body, _ := get(t, srv.URL+"/"); !strings.Contains(body, "front page") {
		t.Error("the edit isn't served")
	}

	write(strings.Replace(devTree, "subject = shop", "subject = nowhere", 1))
	if e := next(); e != "failed" {
		t.Fatalf("after a broken edit: %q", e)
	}
	if code, body, _ := get(t, srv.URL+"/"); code != 200 || !strings.Contains(body, "front page") {
		t.Error("the last build isn't kept")
	}
	if !strings.Contains(log.String(), "doesn't check") {
		t.Errorf("errors not printed:\n%s", log.String())
	}
	write(devTree)
	if e := next(); e != "build" {
		t.Fatalf("after a fix: %q", e)
	}
}

func TestDevFirstBuildFails(t *testing.T) {
	dir := writeFiles(t, map[string]string{"index.heron": "shop: package( {"})
	r := registry.New()
	Register(r)
	id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
	d := newDev(r, id, dir, io.Discard)
	d.build()
	srv := httptest.NewServer(d)
	defer srv.Close()
	code, body, _ := get(t, srv.URL+"/")
	if code != 500 || !strings.Contains(body, "index.heron") || !strings.Contains(body, DevEvents) {
		t.Errorf("%d\n%s", code, body)
	}
}
