package docs

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/aiviarium/heron/internal/core/rpc"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/gen"
	"github.com/aiviarium/heron/internal/core/lens"
	"github.com/aiviarium/heron/internal/core/lint"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// The built theme and islands, from web/docs (`pnpm --filter @heron/docs
// build` copies them here), so generating docs needs no Node.
//
//go:embed assets
var assets embed.FS

// OutDir is where `heron generate docs` writes the site, relative to the
// project directory. Released versions go under OutDir/v/<version>/.
const OutDir = ".heron/docs"

// Asset is a file the pages load.
type Asset struct {
	Path    string // relative to the assets prefix, such as "docs.css"
	Content []byte
	Type    string
}

// Assets returns the theme and the islands' scripts.
func Assets() []Asset {
	var out []Asset
	fs.WalkDir(assets, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := assets.ReadFile(p)
		rel := strings.TrimPrefix(p, "assets/")
		out = append(out, Asset{Path: rel, Content: b, Type: mimeOf(rel)})
		return nil
	})
	return out
}

// Assets returns the built-in assets and the theme's files, which a
// server serves under the assets prefix.
func (s *Site) Assets() []Asset {
	out := Assets()
	if s.Theme != nil {
		out = append(out, s.Theme.Files...)
	}
	return out
}

func mimeOf(p string) string {
	switch filepath.Ext(p) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json"
	case ".woff2":
		return "font/woff2"
	case ".svg":
		return "image/svg+xml"
	case ".txt":
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}

// File is a file of the generated site.
type File struct {
	Path    string
	Content []byte
}

// Files renders the whole site: every page, the data script and the
// assets, as plain files.
func (s *Site) Files() ([]File, error) { return s.files(true) }

// files renders the site's pages and data script, and the assets when
// withAssets is set.
func (s *Site) files(withAssets bool) ([]File, error) {
	if s.ThemeErr != nil {
		return nil, s.ThemeErr
	}
	var out []File
	for _, p := range s.Pages {
		h, err := s.RenderPage(p)
		if err != nil {
			return nil, err
		}
		out = append(out, File{Path: s.outPath(p.File), Content: []byte(h)})
		if withAssets && s.Config.URL != "" && p.Node != nil && s.kindPath(p.Node) == "site.blog" {
			out = append(out, File{Path: s.feedPath(p), Content: s.feed(p)})
		}
		if o := s.outPath(p.File); o != p.File {
			out = append(out, File{Path: p.File, Content: redirect(s.pageLink(p.File))})
		}
	}
	out = append(out, File{Path: s.Opts.Data, Content: s.dataJS()})
	if withAssets {
		for _, a := range s.Assets() {
			out = append(out, File{Path: "_assets/" + a.Path, Content: a.Content})
		}
		if s.Config.Image != "" {
			b, err := os.ReadFile(s.Config.Image)
			if err != nil {
				return nil, fmt.Errorf("site image: %w", err)
			}
			out = append(out, File{Path: s.imagePath(), Content: b})
		}
	}
	return out, nil
}

// DataJS returns the search index and hover cards as the script pages load.
func (s *Site) DataJS() []byte { return s.dataJS() }

// Register installs the docs renderers and the `docs` generation target.
func Register(r *registry.Registry) {
	registerRenderers(r)
	registerAsyncAPI(r)
	registerRPC(r)
	registerAgents(r)
	registerDev(r)
	registerChanges(r)
	r.MustAddLint(registry.Lint{
		Name:    siteAreaLint,
		Summary: "a top-level section left in the catch-all Docs area when the site declares areas",
		Run: func(in any) {
			li := in.(*lint.Input)
			siteNode := siteNodeWithAreas(li.Tree, li.Checker)
			if siteNode == nil {
				return
			}
			ls := NewLenses(li.Tree, li.Checker, Options{Registry: r, noTheme: true})
			at := siteBlockPos(siteNode)
			for _, w := range ls.Warnings() {
				li.Report(siteNode, at, w.Severity, w.Message)
			}
		},
	})
	if err := r.SetGenerator(registry.Generator{Path: "site.config", Target: "docs", Generate: func(ctx context.Context, in any) ([]registry.GeneratedFile, error) {
		gi := in.(*gen.Input)
		files, _, err := buildSite(ctx, r, gi.Tree, gi.Checker, gi.Dir, filepath.Join(gi.Dir, OutDir), "", 0)
		if err != nil {
			return nil, err
		}
		var out []registry.GeneratedFile
		for _, f := range files {
			out = append(out, registry.GeneratedFile{Path: OutDir + "/" + f.Path, Content: f.Content, Ignored: true})
		}
		manifest, err := removeStale(filepath.Join(gi.Dir, OutDir), out)
		if err != nil {
			return nil, err
		}
		out = append(out, registry.GeneratedFile{Path: OutDir + "/" + manifestName, Content: manifest, Ignored: true})
		return out, nil
	}}); err != nil {
		panic(err)
	}
}

func siteNodeWithAreas(t *resolve.Tree, c *types.Checker) *resolve.Node {
	d := t.Root.Child("site")
	if d == nil {
		return nil
	}
	if k := c.KindOf(d); k == nil || k.Path() != "site.config" {
		return nil
	}
	kind := func(n *resolve.Node) string {
		if k := c.KindOf(n); k != nil {
			return k.Path()
		}
		return ""
	}
	for _, ch := range d.Children {
		switch kind(ch) {
		case "site.area":
			return d
		case "site.group":
			for _, gch := range ch.Children {
				if kind(gch) == "site.area" {
					return d
				}
			}
		}
	}
	return nil
}

// buildSite renders a checked tree's site, its mounted sites in their
// folders, its agent export and llms.txt, at paths from the site's root.
// out is the folder it's written to, whose released builds the version
// switch offers; url is the site URL where the tree sets none.
func buildSite(ctx context.Context, r *registry.Registry, t *resolve.Tree, c *types.Checker, dir, out, url string, depth int) ([]File, *Lenses, error) {
	loaded, warnings, err := RunLoaders(ctx, t, c, r, dir)
	if err != nil {
		return nil, nil, err
	}
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, "heron generate: "+w)
	}
	versions := releasedVersions(out)
	if loaded.HasVersions {
		versions = loaded.Versions
	}
	ls := NewLenses(t, c, Options{Registry: r, Versions: versions, Releases: loaded.Releases, URL: url})
	for _, w := range ls.Warnings() {
		fmt.Fprintln(os.Stderr, "heron generate: "+w.Message)
	}
	if in, ok := ctx.Value(inputsKey{}).(*inputs); ok {
		in.add(t, ls)
	}
	var files []File
	var cards []MountCard
	root := ls.Default()
	for _, m := range root.Config.Mounts {
		if depth > 4 {
			return nil, nil, fmt.Errorf("mount %s: mounts nest more than 4 deep", m.Path)
		}
		entry := m.Entry
		if st, err := os.Stat(entry); err == nil && st.IsDir() {
			entry = filepath.Join(entry, "index.heron")
		}
		id, err := resolve.Canonical(entry)
		if err != nil {
			return nil, nil, fmt.Errorf("mount %s: %w", m.Path, err)
		}
		res := check.NewSession().Check(id)
		for _, d := range res.Diags {
			if d.Severity == diag.Error {
				return nil, nil, fmt.Errorf("mount %s: %s: %s", m.Path, d.File, d.Message)
			}
		}
		murl := ""
		if root.Config.URL != "" {
			murl = root.Config.URL + m.Path + "/"
		}
		mfiles, mls, err := buildSite(ctx, r, res.Tree, res.Checker, filepath.Dir(entry), filepath.Join(out, m.Path), murl, depth+1)
		if err != nil {
			return nil, nil, fmt.Errorf("mount %s: %w", m.Path, err)
		}
		for _, f := range mfiles {
			f.Path = m.Path + "/" + f.Path
			files = append(files, f)
		}
		ms := mls.Default()
		card := MountCard{Path: m.Path, Title: ms.title(), Text: ms.description(ms.Home)}
		if th := ms.Theme; th != nil && th.Logo != "" && th.Wordmark {
			card.Logo, card.LogoLight = "_assets/"+th.Logo, ""
			if th.LogoLight != "" {
				card.LogoLight = "_assets/" + th.LogoLight
			}
		}
		cards = append(cards, card)
	}
	for _, s := range ls.sites {
		s.Opts.Mounts = cards
	}
	pages, err := ls.Files()
	if err != nil {
		return nil, nil, err
	}
	files = append(files, pages...)
	// The agent export, under the agent lens's prefix, and llms.txt at
	// the site's root leading into it.
	agents, err := Agents(t, c, AgentOptions{})
	if err != nil {
		return nil, nil, err
	}
	prefix := lens.Agent(t, c).Prefix
	if prefix == "" {
		prefix = "agents"
	}
	for _, f := range agents {
		files = append(files, File{Path: prefix + "/" + f.Path, Content: f.Content})
	}
	files = append(files, File{Path: LLMsTxt, Content: LLMsFor(agents, prefix+"/")})
	vj, _ := json.Marshal(versions)
	files = append(files, File{Path: "versions.json", Content: append(vj, '\n')})
	return files, ls, nil
}

// asyncAPIDir is where `heron generate asyncapi` writes its documents.
const asyncAPIDir = ".heron/asyncapi"

func registerAsyncAPI(r *registry.Registry) {
	if err := r.SetGenerator(registry.Generator{Path: "docs.asyncapi", Target: "asyncapi", OnRequest: true, Generate: func(ctx context.Context, in any) ([]registry.GeneratedFile, error) {
		gi := in.(*gen.Input)
		var out []registry.GeneratedFile
		docs := AsyncAPI(gi.Tree, gi.Checker)
		names := make([]string, 0, len(docs))
		for n := range docs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, registry.GeneratedFile{Path: asyncAPIDir + "/" + n, Content: docs[n], Ignored: true})
		}
		return out, nil
	}}); err != nil {
		panic(err)
	}
}

// protoDir, openRPCDir, sparrowDir and cddlDir are where `heron generate
// proto`, `heron generate openrpc`, `heron generate sparrow` and `heron
// generate cddl` write.
const (
	protoDir   = ".heron/proto"
	openRPCDir = ".heron/openrpc"
	sparrowDir = ".heron/sparrow"
	cddlDir    = ".heron/cddl"
)

func registerRPC(r *registry.Registry) {
	if err := r.SetGenerator(registry.Generator{Path: "docs.proto", Target: "proto", OnRequest: true, Generate: func(ctx context.Context, in any) ([]registry.GeneratedFile, error) {
		gi := in.(*gen.Input)
		var out []registry.GeneratedFile
		for _, f := range rpc.Build(gi.Tree, gi.Checker).ProtoFiles() {
			out = append(out, registry.GeneratedFile{Path: protoDir + "/" + f.Path, Content: f.Content, Ignored: true})
		}
		return out, nil
	}}); err != nil {
		panic(err)
	}
	if err := r.SetGenerator(registry.Generator{Path: "docs.sparrow", Target: "sparrow", OnRequest: true, Generate: func(ctx context.Context, in any) ([]registry.GeneratedFile, error) {
		gi := in.(*gen.Input)
		m := rpc.Build(gi.Tree, gi.Checker)
		files, err := m.SparrowFiles()
		if err != nil {
			return nil, err
		}
		var out []registry.GeneratedFile
		for _, f := range files {
			out = append(out, registry.GeneratedFile{Path: sparrowDir + "/" + f.Path, Content: f.Content, Ignored: true})
		}
		// sparrow.lock records each facet as released, beside the entry
		// file, and is committed with the tree.
		lock, err := m.SparrowLockFor()
		if err != nil {
			return nil, err
		}
		if lock != nil && gi.Tree.Entry != nil {
			rel, err := filepath.Rel(gi.Dir, filepath.Join(gi.Tree.Entry.ID.Dir(), rpc.SparrowLockFile))
			if err == nil && !strings.HasPrefix(rel, "..") {
				out = append(out, registry.GeneratedFile{Path: filepath.ToSlash(rel), Content: lock})
			}
		}
		return out, nil
	}}); err != nil {
		panic(err)
	}
	if err := r.SetGenerator(registry.Generator{Path: "docs.cddl", Target: "cddl", OnRequest: true, Generate: func(ctx context.Context, in any) ([]registry.GeneratedFile, error) {
		gi := in.(*gen.Input)
		var out []registry.GeneratedFile
		for _, f := range rpc.Formats(gi.Tree, gi.Checker).Formats {
			out = append(out, registry.GeneratedFile{Path: cddlDir + "/" + f.Name + ".cddl", Content: []byte(f.CDDL()), Ignored: true})
		}
		return out, nil
	}}); err != nil {
		panic(err)
	}
	if err := r.SetGenerator(registry.Generator{Path: "docs.openrpc", Target: "openrpc", OnRequest: true, Generate: func(ctx context.Context, in any) ([]registry.GeneratedFile, error) {
		gi := in.(*gen.Input)
		docs := OpenRPC(gi.Tree, gi.Checker)
		names := make([]string, 0, len(docs))
		for n := range docs {
			names = append(names, n)
		}
		sort.Strings(names)
		var out []registry.GeneratedFile
		for _, n := range names {
			out = append(out, registry.GeneratedFile{Path: openRPCDir + "/" + n, Content: docs[n], Ignored: true})
		}
		return out, nil
	}}); err != nil {
		panic(err)
	}
}

// releasedVersions lists the builds already written under OutDir/v/.
func releasedVersions(dir string) []string {
	ents, err := os.ReadDir(filepath.Join(dir, "v"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Slice(out, func(i, j int) bool { return versionLess(out[j], out[i]) })
	return out
}

// versionLess orders versions as a Version is ordered: by their numbers,
// with a pre-release (after -) before its release, and any other name by
// its text.
func versionLess(a, b string) bool {
	an, apre, _ := strings.Cut(a, "-")
	bn, bpre, _ := strings.Cut(b, "-")
	as, bs := strings.Split(an, "."), strings.Split(bn, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		var xerr, yerr error
		if i < len(as) {
			x, xerr = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, yerr = strconv.Atoi(bs[i])
		}
		if xerr != nil || yerr != nil {
			return a < b
		}
		if x != y {
			return x < y
		}
	}
	if (apre == "") != (bpre == "") {
		return apre != ""
	}
	return apre < bpre
}

// manifestName is the file listing what the last run wrote in OutDir.
const manifestName = ".manifest"

// removeStale removes the files the previous run's manifest lists that
// this run doesn't write, and returns this run's manifest. A file the
// previous manifest doesn't list is someone else's and stays.
func removeStale(dir string, files []registry.GeneratedFile) ([]byte, error) {
	return removeStaleIn(dir, OutDir, files)
}

// removeStaleIn is removeStale for the files written under out.
func removeStaleIn(dir, out string, files []registry.GeneratedFile) ([]byte, error) {
	now := map[string]bool{}
	var lines []string
	for _, f := range files {
		rel := strings.TrimPrefix(f.Path, out+"/")
		now[rel] = true
		lines = append(lines, rel)
	}
	sort.Strings(lines)
	if old, err := os.ReadFile(filepath.Join(dir, manifestName)); err == nil {
		for _, rel := range strings.Split(string(old), "\n") {
			rel = strings.TrimSpace(rel)
			if rel == "" || now[rel] || strings.Contains(rel, "..") {
				continue
			}
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(rel))); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	return []byte(strings.Join(lines, "\n") + "\n"), nil
}

// assetVersions are the content hashes of the built-in assets, which the
// pages put in the assets' URLs so a cache keeps an asset until it
// changes.
var assetVersions = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	for _, a := range Assets() {
		out[a.Path] = contentVersion(a.Content)
	}
	return out
})

func assetVersion(path string) string { return assetVersions()[path] }

// contentVersion is a short hash of a file's content.
func contentVersion(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:6])
}

// AgentsDir is where `heron generate agents` writes the agent export.
const AgentsDir = ".heron/agents"

// PackKey is the generation input's option naming the node whose context
// pack the agents target writes.
const PackKey = "pack"

func registerAgents(r *registry.Registry) {
	if err := r.SetGenerator(registry.Generator{Path: "docs.agents", Target: "agents", Generate: func(ctx context.Context, in any) ([]registry.GeneratedFile, error) {
		gi := in.(*gen.Input)
		files, err := Agents(gi.Tree, gi.Checker, AgentOptions{Pack: gi.Options[PackKey]})
		if err != nil {
			return nil, err
		}
		var out []registry.GeneratedFile
		for _, f := range files {
			out = append(out, registry.GeneratedFile{Path: AgentsDir + "/" + f.Path, Content: f.Content, Ignored: true})
		}
		manifest, err := removeStaleIn(filepath.Join(gi.Dir, AgentsDir), AgentsDir, out)
		if err != nil {
			return nil, err
		}
		out = append(out, registry.GeneratedFile{Path: AgentsDir + "/" + manifestName, Content: manifest, Ignored: true})
		return out, nil
	}}); err != nil {
		panic(err)
	}
}
