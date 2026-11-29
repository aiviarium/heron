package docs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// DevEvents is where `heron dev` sends the builds to the pages it serves.
const DevEvents = "/_heron/events"

func registerDev(r *registry.Registry) {
	r.MustAddCommand(registry.Command{
		Name:    "dev",
		Summary: "Preview the docs site, rebuilt and reloaded on every change",
		Usage:   "[--addr host:port] [--entry file]",
		Run:     func(env *registry.Env, args []string) int { return devCommand(env, args, r) },
	})
}

func devCommand(env *registry.Env, args []string, r *registry.Registry) int {
	fl := flag.NewFlagSet("dev", flag.ContinueOnError)
	fl.SetOutput(env.Stderr)
	addr := fl.String("addr", "127.0.0.1:7341", "the address to listen on; port 0 picks a free one")
	entry := fl.String("entry", ".", "the entry point: a file, or a directory's index.heron")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	if fl.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "heron dev: unexpected argument %q\n", fl.Arg(0))
		return 2
	}
	e := *entry
	if !filepath.IsAbs(e) {
		e = filepath.Join(env.Dir, e)
	}
	if st, err := os.Stat(e); err == nil && st.IsDir() {
		e = filepath.Join(e, "index.heron")
	}
	id, err := resolve.Canonical(e)
	if err != nil {
		fmt.Fprintln(env.Stderr, "heron dev:", err)
		return 2
	}
	d := newDev(r, id, env.Dir, env.Stderr)
	d.build()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintln(env.Stderr, "heron dev:", err)
		return 1
	}
	fmt.Fprintf(env.Stdout, "http://%s/\n", ln.Addr())
	go d.watch(context.Background(), 300*time.Millisecond)
	srv := &http.Server{Handler: d, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(env.Stderr, "heron dev:", err)
		return 1
	}
	return 0
}

// inputs gathers the folders a build read, for `heron dev` to watch.
type inputs struct{ dirs map[string]bool }

type inputsKey struct{}

func (in *inputs) add(t *resolve.Tree, ls *Lenses) {
	files := append([]*resolve.File{}, t.Files...)
	for _, p := range t.Imports {
		if p.Tree != nil && p.Git == nil {
			files = append(files, p.Tree.Files...)
		}
	}
	for _, f := range files {
		if f.Expansion != nil || f.ID.IsStd() {
			continue
		}
		in.dirs[f.ID.Dir()] = true
	}
	if th := ls.Default().Theme; th != nil {
		in.dirs[th.Dir] = true
	}
	if img := ls.Default().Config.Image; img != "" {
		in.dirs[filepath.Dir(img)] = true
	}
}

// dev is the site `heron dev` serves: the last build that succeeded, and
// the errors of the last one, if it failed.
type dev struct {
	r      *registry.Registry
	entry  resolve.FileID
	dir    string
	stderr io.Writer

	mu    sync.Mutex
	files map[string][]byte
	id    string
	errs  string
	dirs  []string
	subs  map[chan struct{}]bool
}

func newDev(r *registry.Registry, entry resolve.FileID, dir string, stderr io.Writer) *dev {
	return &dev{r: r, entry: entry, dir: dir, stderr: stderr, subs: map[chan struct{}]bool{}}
}

// build builds the site and serves it, or keeps the last build and
// serves the errors over it.
func (d *dev) build() {
	in := &inputs{dirs: map[string]bool{d.entry.Dir(): true}}
	start := time.Now()
	files, errs := d.run(in)
	var dirs []string
	for k := range in.dirs {
		dirs = append(dirs, k)
	}
	sort.Strings(dirs)
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(dirs) > 1 || d.dirs == nil {
		d.dirs = dirs
	}
	if errs != "" {
		fmt.Fprint(d.stderr, errs)
		d.errs = errs
	} else {
		h := sha256.New()
		paths := make([]string, 0, len(files))
		for p := range files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			h.Write([]byte(p))
			h.Write(files[p])
		}
		d.files, d.errs, d.id = files, "", hex.EncodeToString(h.Sum(nil)[:8])
		fmt.Fprintf(d.stderr, "heron dev: built %d files in %s\n", len(files), time.Since(start).Round(10*time.Millisecond))
	}
	for c := range d.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (d *dev) run(in *inputs) (map[string][]byte, string) {
	s := check.NewSession()
	res := s.Check(d.entry)
	if res.Diags.HasErrors() {
		var b strings.Builder
		for _, dg := range res.Diags {
			if dg.Severity == diag.Error {
				b.WriteString(diag.Format(dg, s.Pos) + "\n")
			}
		}
		b.WriteString("heron dev: the tree doesn't check\n")
		return nil, b.String()
	}
	ctx := context.WithValue(context.Background(), inputsKey{}, in)
	files, _, err := buildSite(ctx, d.r, res.Tree, res.Checker, d.dir, filepath.Join(d.dir, OutDir), "", 0)
	if err != nil {
		return nil, "heron dev: " + err.Error() + "\n"
	}
	out := make(map[string][]byte, len(files))
	for _, f := range files {
		out[f.Path] = f.Content
	}
	return out, ""
}

// watch rebuilds the site whenever a file in the folders the last build
// read changes, until ctx ends.
func (d *dev) watch(ctx context.Context, every time.Duration) {
	last := d.stamp()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if now := d.stamp(); now != last {
			// A change during the build shows in the next stamp; only a
			// build that finds new folders takes a new one.
			before := d.watched()
			last = now
			d.build()
			if d.watched() != before {
				last = d.stamp()
			}
		}
	}
}

// stamp sums the names, sizes and times of the files in the watched
// folders, leaving out hidden folders and node_modules below them.
func (d *dev) stamp() string {
	d.mu.Lock()
	dirs := d.dirs
	d.mu.Unlock()
	h := sha256.New()
	seen := map[string]bool{}
	for _, root := range dirs {
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if e.IsDir() {
				if p != root && (strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if seen[p] {
				return nil
			}
			seen[p] = true
			if info, err := e.Info(); err == nil {
				fmt.Fprintf(h, "%s\x00%d\x00%d\n", p, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (d *dev) watched() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return strings.Join(d.dirs, "\x00")
}

func (d *dev) state() (string, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.id, d.errs
}

func (d *dev) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == DevEvents {
		d.events(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	d.mu.Lock()
	files, errs := d.files, d.errs
	d.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if files == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>heron dev</title><pre>`+esc(errs)+`</pre>`+devScript)
		return
	}
	name := p
	switch {
	case p == "" || p == ".":
		name = "index.html"
	case strings.HasSuffix(r.URL.Path, "/"):
		name = p + "/index.html"
	}
	body, ok := files[name]
	if !ok {
		if _, dir := files[path.Join(p, "index.html")]; dir {
			http.Redirect(w, r, "/"+p+"/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
		return
	}
	ctype := mimeOf(name)
	if strings.HasSuffix(name, ".html") {
		ctype = "text/html; charset=utf-8"
		s := string(body)
		if i := strings.LastIndex(s, "</body>"); i >= 0 {
			s = s[:i] + devScript + s[i:]
		} else {
			s += devScript
		}
		body = []byte(s)
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(body)
}

// events streams the build each page should show: its id, or the errors
// of the last build when it failed.
func (d *dev) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	c := make(chan struct{}, 1)
	d.mu.Lock()
	d.subs[c] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.subs, c)
		d.mu.Unlock()
	}()
	send := func() {
		id, errs := d.state()
		if errs != "" {
			b, _ := json.Marshal(errs)
			fmt.Fprintf(w, "event: failed\ndata: %s\n\n", b)
		} else {
			fmt.Fprintf(w, "event: build\ndata: %s\n\n", id)
		}
		fl.Flush()
	}
	send()
	keep := time.NewTicker(20 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-c:
			send()
		case <-keep.C:
			_, _ = io.WriteString(w, ": keep-alive\n\n")
			fl.Flush()
		}
	}
}

// devScript reloads the page when the build it shows is replaced, and
// shows a failed build's errors over it.
const devScript = `<script>(()=>{let first=null,box=null;const es=new EventSource("` + DevEvents + `");
es.addEventListener("build",e=>{if(first===null&&!box){first=e.data;return}if(e.data!==first||box)location.reload()});
es.addEventListener("failed",e=>{if(!box){box=document.createElement("div");box.id="heron-dev-errors";box.setAttribute("role","alert");
box.style.cssText="position:fixed;inset:auto 1rem 1rem 1rem;z-index:2147483647;max-height:50vh;overflow:auto;padding:1rem 1.25rem;border-radius:10px;background:#1b1012;color:#ffd7d7;border:1px solid #ff6b6b;font:13px/1.5 ui-monospace,monospace;white-space:pre-wrap;box-shadow:0 10px 30px rgba(0,0,0,.4)";
document.body.appendChild(box)}box.textContent=JSON.parse(e.data)});})();</script>`
