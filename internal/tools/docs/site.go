// Package docs renders a checked Heron tree as documentation: the static
// site `heron generate docs` writes, and the pages, nodes and fragments the
// spec browser and the language server's heron/preview show. Every kind
// renders through the renderer registered for it (registry.SetRenderer); a
// kind without one falls back to its fields and children.
package docs

import (
	"github.com/aiviarium/heron/internal/core/icon"
	"github.com/aiviarium/heron/internal/core/jsonnames"
	"github.com/aiviarium/heron/internal/core/rpc"
	"slices"
	"sort"
	"strings"

	"github.com/aiviarium/heron/internal/core/lens"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/specmodel"
	"github.com/aiviarium/heron/internal/core/syntax"
	"github.com/aiviarium/heron/internal/core/types"
)

// Options configure a site.
type Options struct {
	// URL is the site URL where the tree's site block sets none, as a
	// mounted site's is its root's followed by its path.
	URL string
	// Mounts are the mounted sites the home page shows as cards.
	Mounts []MountCard
	// Title is the site's name in the top bar; it defaults to the root
	// project's display name, or the entry file's directory.
	Title string
	// Version is the version this build documents ("" for the working
	// tree); Versions lists the released builds the switch offers.
	Version  string
	Versions []string
	// Releases are what the docs block's releases loader returned, for the
	// releases page, newest first.
	Releases []Release
	// Registry supplies renderers registered by packages and later units;
	// nil uses only the built-in ones.
	Registry *registry.Registry
	// Href rewrites a page's file name into a link, for a server that
	// serves pages under another scheme; nil links to the file names.
	Href func(file string) string
	// URLs is URLsClean or URLsFiles, in place of the docs block's urls.
	URLs string
	// Assets is the prefix of the asset URLs, "_assets/" by default.
	Assets string
	// Data is the path of the data script, Assets + "data.js" unless set.
	Data string
	// Lens is the lens the site renders; nil renders everything, as the
	// explore lens does.
	Lens *lens.Lens
	// ServedOps are the ops of the API the serving server publishes, as
	// spec_server.agent_export, when `heron serve` serves the site; their pages
	// offer Try it against the page's own origin.
	ServedOps map[string]bool
}

// ServerAPI is the name of the API `heron serve` publishes.
const ServerAPI = "spec_server"

// Page is one page of the site.
type Page struct {
	Node  *resolve.Node // nil for the glossary and the site's own pages
	File  string        // file name, such as "orders.ordering.html"
	Title string
	// Layout is "home", "section", "api", "op", "type", "glossary",
	// "features", "gaps" or "diagnostics"; a docs block's
	// layout(…) sets "api", "changelog" or
	// "landing" on sections.
	Layout string
	Area   *Area
	Parent *Page
	// Children are the pages listed below this one in the navigation.
	Children []*Page
	// Method is an op's HTTP method, shown in the navigation.
	Method string
	// BindMethods is what the navigation shows for each binding of an op
	// with more than one, as {grpc, RPC}.
	BindMethods [][2]string
	// icon is the icon a page without a node shows before its title, as
	// a kind's page shows the kind's.
	icon string
	prev *Page
	next *Page
}

// Area is a top-level part of the site with its own navigation tree: a
// tab in the top bar, or an entry of the area switcher at the top of the
// sidebar.
type Area struct {
	Key   string // "docs", "reference", or "area:" and the node's path
	Title string
	// Node is the top-level node an `area(…)` of the docs block names;
	// nil for Docs and Reference.
	Node *resolve.Node
	// Menu is set for an area the docs block offers in the switcher.
	Menu   bool
	Pages  []*Page // top-level navigation entries
	Groups []NavGroup
}

// NavGroup is a labelled group of navigation entries.
type NavGroup struct {
	Title string
	// Head is the page the group's label links to, if any: a TOPIC
	// group's section.
	Head  *Page
	Pages []*Page
	// Types are an api's types, listed after its ops in a group of their
	// own that opens.
	Types []*Page
	// Part is the part of the area the group is in, as the Reference's
	// API, Schema and CLI, headed where more than one part has a group.
	Part string
	// Fold shows the group's pages in a disclosure titled with its title,
	// closed unless the page shown is one of them.
	Fold bool
}

// Site is a tree prepared for rendering.
type Site struct {
	Tree    *resolve.Tree
	Checker *types.Checker
	Opts    Options
	// Config is what the tree's `site { … }` block sets.
	Config Config
	// Theme is the theme package the docs block names, if it loaded;
	// ThemeErr says why it didn't.
	Theme    *Theme
	ThemeErr error

	Pages []*Page
	Areas []*Area
	Home  *Page
	// sitePages are the pages of the whole site, as the features, errors,
	// glossary and gaps pages, listed at the bottom of every sidebar.
	sitePages []*Page
	// gaps is the intent gaps by feature, in a lens that shows them.
	gaps []gapGroup
	// partKind holds std/spec's kind part, or nil, once looked up;
	// carried is what a contract entry carries out, once read.
	partKind []*resolve.Node
	carried  map[*resolve.Node]bool
	// contractShown is whether the lens shows contract coverage, once
	// worked out.
	contractShown *bool

	pageOf    map[*resolve.Node]*Page
	anchorOf  map[*resolve.Node]*Page // the page a node is shown on
	back      map[*resolve.Node]map[string][]*resolve.Node
	backlinks map[*resolve.Node][]*resolve.Node
	ownerOf   map[*syntax.Node]*resolve.Node
	cards     map[string]card
	terms     []*resolve.Node
	// diagnostics are the tree's diagnostic nodes, for their index.
	diagnostics []*resolve.Node
	types       []*resolve.Node
	errors      []*resolve.Node
	// grammarSources lists the grammars by their source file, once read.
	grammarSources map[string][]*resolve.Node
	apis           []*resolve.Node
	lifecycles     []*resolve.Node
	// icons are the icons the tree's packages declare, once read; anchors
	// the nodes by their anchors, once indexed.
	icons        *icon.Set
	navIcons     map[*Page]string // each entry's icon in the navigation, once worked out
	anchors      map[string]*resolve.Node
	implementors map[*resolve.Node][]*resolve.Node
	// rpcModel is the tree's RPC projection, built on first use, and
	// formatSet its formats.
	rpcModel  *rpc.Model
	formatSet *rpc.FormatSet
	formats   []*resolve.Node
	// jsonNames are the names in JSON the binding being rendered gives,
	// while its pages are written.
	jsonNames jsonnames.Names

	// modes memoizes how the lens renders each node; lenses is the set
	// of lens sites this one belongs to, if any.
	modes  map[*resolve.Node]lens.Mode
	places map[*resolve.Node]bool
	lenses *Lenses
	// fenceTitle titles the next code block prose renders, once.
	fenceTitle string
	// mdHref is where a link of the agent export to a node leads, or ""
	// when the export doesn't hold the node.
	mdHref func(n *resolve.Node) string
	// slugs are the folders of the pages by file name, with clean URLs.
	slugs map[string]string
	// kindPaths memoizes kindPath, for a site whose tree no longer
	// changes, as the agent export's.
	kindPaths map[*resolve.Node]string
	// imported are the area nodes of imported packages the site documents,
	// and importedRoots those of them no other is above, in the order the
	// docs block declares them.
	imported      map[*resolve.Node]bool
	importedRoots []*resolve.Node
	// throwers maps an error to the first op or api whose @throws names it.
	throwers map[*resolve.Node]*resolve.Node
	// commandThrows are the errors a command's @throws names.
	commandThrows map[*resolve.Node]bool
	// schema is the schema reference, when the tree imports std/schema.
	schema *schemaRef
}

// New prepares a site for a checked tree.
func New(t *resolve.Tree, c *types.Checker, opts Options) *Site {
	if opts.Assets == "" {
		opts.Assets = "_assets/"
	}
	if opts.Data == "" {
		opts.Data = opts.Assets + "data.js"
	}
	s := &Site{
		Tree: t, Checker: c, Opts: opts,
		pageOf:       map[*resolve.Node]*Page{},
		anchorOf:     map[*resolve.Node]*Page{},
		backlinks:    map[*resolve.Node][]*resolve.Node{},
		ownerOf:      map[*syntax.Node]*resolve.Node{},
		cards:        map[string]card{},
		implementors: map[*resolve.Node][]*resolve.Node{},
		modes:        map[*resolve.Node]lens.Mode{},
		places:       map[*resolve.Node]bool{},
	}
	s.readConfig()
	s.importedAreas()
	if s.Config.Theme != "" {
		s.Theme, s.ThemeErr = LoadTheme(s.Config.Theme, s.Config.ThemeDir)
	}
	s.classify()
	// The apis by the count of their ops, the highest first, as declared
	// among equals: a site's main API leads its reference.
	ops := func(a *resolve.Node) int {
		n := 0
		for _, c := range a.Children {
			if s.kindPath(c) == "types.op" {
				n++
			}
		}
		return n
	}
	sort.SliceStable(s.apis, func(i, j int) bool { return ops(s.apis[i]) > ops(s.apis[j]) })
	s.buildPages()
	s.assignSlugs()
	s.buildBacklinks()
	return s
}

// rpc is the tree's RPC projection: its gRPC services and JSON-RPC
// methods, as the checker and the generators read them.
func (s *Site) rpc() *rpc.Model {
	if s.rpcModel == nil {
		s.rpcModel = rpc.Build(s.Tree, s.Checker)
	}
	return s.rpcModel
}

// kindPath is the declaration path of a node's kind, such as "spec.rule".
func (s *Site) kindPath(n *resolve.Node) string {
	if p, ok := s.kindPaths[n]; ok {
		return p
	}
	p := ""
	if k := s.Checker.KindOf(n); k != nil {
		p = k.Path()
	}
	// A service is laid out as an api was, and its calls and
	// notifications as ops: the pages and the renderers are one for both.
	switch p {
	case "types.service":
		p = "types.api"
	case "types.call", "types.notification":
		p = "types.op"
	}
	if s.kindPaths != nil {
		s.kindPaths[n] = p
	}
	return p
}

// own reports whether a node is documented by the site: one of the tree's
// own, or one under an area the docs block declares on a package the tree
// imports, so a docs tree can document the spec it imports. A mounted node,
// the import's stand-in at the root, and the nodes of the standard
// packages never are.
func (s *Site) own(n *resolve.Node) bool {
	if n == nil {
		return false
	}
	for x := n; x != nil; x = x.Parent {
		if x.Shape == resolve.ShapeMounted {
			return false
		}
	}
	if n.Decl.File != nil && n.Decl.File.ID.IsStd() && !n.Invoked() {
		return false
	}
	return true
}

// origin is the package node a mounted node stands for, or the node.
func origin(n *resolve.Node) *resolve.Node {
	for n != nil && n.Origin != nil {
		n = n.Origin
	}
	return n
}

// importedAreas points each area the docs block declares on a node of an
// imported package at that package's own node, and keeps it as a root the
// site documents beside the tree.
func (s *Site) importedAreas() {
	s.imported = map[*resolve.Node]bool{}
	s.importedRoots = nil
	// imported is the node an area or the subject names, in the package
	// the tree imports, or nil for a node of the tree.
	imported := func(n *resolve.Node) *resolve.Node {
		n = origin(n)
		if s.inTree(n) {
			return nil
		}
		if n.Parent == nil {
			// The root of an imported package's tree: the package node it
			// holds, which titles it.
			for _, c := range n.Children {
				if resolve.IsPackageNode(c) {
					n = c
				}
			}
		}
		s.imported[n] = true
		return n
	}
	var named []*resolve.Node
	if s.Config.Subject != nil {
		if n := imported(s.Config.Subject); n != nil {
			s.Config.Subject = n
			named = append(named, n)
		} else {
			s.Config.Subject = nil
		}
	}
	for _, a := range s.Config.Areas {
		if n := imported(a.Node); n != nil {
			a.Node = n
			named = append(named, n)
		}
	}
	for _, n := range named {
		nested := false
		for x := n.Parent; x != nil; x = x.Parent {
			if s.imported[x] {
				nested = true
			}
		}
		if !nested && !slices.Contains(s.importedRoots, n) {
			s.importedRoots = append(s.importedRoots, n)
		}
	}
}

// inTree reports whether a node is below the tree's root, not in the tree
// of a package it imports.
func (s *Site) inTree(n *resolve.Node) bool {
	for x := n; x != nil; x = x.Parent {
		if x == s.Tree.Root {
			return true
		}
	}
	return false
}

// underImported reports whether a node is an imported area or inside one.
func (s *Site) underImported(n *resolve.Node) bool {
	for x := n; x != nil; x = x.Parent {
		if s.imported[x] {
			return true
		}
	}
	return false
}

// leadsToImported reports whether an imported area is the node or below it.
func (s *Site) leadsToImported(n *resolve.Node) bool {
	for r := range s.imported {
		for x := r; x != nil; x = x.Parent {
			if x == n {
				return true
			}
		}
	}
	return false
}

// walk visits the tree's nodes, then those of the imported areas.
func (s *Site) walk(f func(*resolve.Node)) {
	s.Tree.Walk(f)
	var visit func(n *resolve.Node)
	visit = func(n *resolve.Node) {
		f(n)
		for _, c := range n.Children {
			visit(c)
		}
	}
	for _, r := range s.importedRoots {
		visit(r)
	}
}

func (s *Site) classify() {
	s.walk(func(n *resolve.Node) {
		if !s.own(n) || n.Name == "" && n.Shape != resolve.ShapeAnon || s.hidden(n) || !s.kept(n) {
			return
		}
		switch k := s.kindPath(n); {
		case k == "spec.term":
			s.terms = append(s.terms, n)
		case k == "types.error" && s.inReference(n):
			s.errors = append(s.errors, n)
		case k == "types.error":
			s.diagnostics = append(s.diagnostics, n)
		case k == "types.api":
			s.apis = append(s.apis, n)
		case k == "apis.format":
			s.formats = append(s.formats, n)
		case k == "spec.states":
			s.lifecycles = append(s.lifecycles, n)
		case s.isTypeDecl(n):
			s.types = append(s.types, n)
			for _, i := range s.Checker.Implements(n) {
				s.implementors[i] = append(s.implementors[i], n)
			}
		}
	})
}

// isTypeDecl reports whether a node declares a type, enum, union or
// interface of the documented tree.
func (s *Site) isTypeDecl(n *resolve.Node) bool {
	if n.Name == "" || n.Shape != resolve.ShapeDeclared {
		return false
	}
	switch s.kindPath(n) {
	case "types.type", "types.enum", "types.union", "types.interface":
		return true
	}
	return false
}

// inReference reports whether an error is part of a data model, as an
// api's errors are, rather than a diagnostic of a section: it stands in no
// node of a kind, as a type in a model file does, so it gets a page of its
// own in the reference, beside the types.
func (s *Site) inReference(n *resolve.Node) bool {
	return n.Shape == resolve.ShapeDeclared && (n.Parent == nil || n.Parent.Shape == resolve.ShapeRoot || s.Checker.KindOf(n.Parent) == nil)
}

// pageKinds are the kinds whose nodes get pages of their own at any depth:
// a feature, a command, a use case and a screen are each read on their own.
var pageKinds = map[string]bool{
	"spec.feature": true,
	"spec.command": true,
	"spec.usecase": true,
	"spec.screen":  true,
}

// isPageNode reports whether a node gets a page of its own.
func (s *Site) isPageNode(n *resolve.Node, sectionDepth int) bool {
	if !s.own(n) || n.Name == "" || s.hidden(n) {
		return false
	}
	switch k := s.kindPath(n); {
	case s.authored(n):
		return true
	case k == "doc.section":
		return sectionDepth < s.depth() && s.hasContent(n)
	case k == "types.api", k == "types.op", pageKinds[k]:
		return true
	case k == "" && n.Shape == resolve.ShapeScoped:
		return s.hasDocs(n) && sectionDepth < s.depth() && s.hasContent(n)
	}
	return s.isTypeDecl(n)
}

// hasDocs reports whether a scope holds anything the docs show.
func (s *Site) hasDocs(n *resolve.Node) bool {
	if len(n.Prose) > 0 && n.Shape == resolve.ShapeScoped {
		// A folder whose index file opens with prose, as a section does.
		return true
	}
	for _, c := range n.Children {
		switch k := s.kindPath(c); {
		case strings.HasPrefix(k, "spec."), strings.HasPrefix(k, "doc."), strings.HasPrefix(k, "grammar."):
			return true
		}
	}
	return false
}

// depth is how many levels of sections get pages: the lens's depth when
// it sets one, else the docs block's.
func (s *Site) depth() int {
	if l := s.Opts.Lens; l != nil && l.Depth > 0 {
		return l.Depth
	}
	return s.Config.Depth
}

func (s *Site) fileFor(n *resolve.Node) string {
	return n.Path() + ".html"
}

func (s *Site) buildPages() {
	docs := &Area{Key: "docs", Title: label("docs.area.docs")}
	ref := &Area{Key: "reference", Title: label("docs.area.reference")}
	s.Home = &Page{Node: s.Tree.Root, File: "index.html", Title: s.title(), Layout: "home", Area: docs}
	if hn := s.homeOf(); hn != nil {
		s.Home.Title = displayName(s, hn)
		s.Home.Layout = "hero"
	}
	s.add(s.Home)

	// Sections and documented scopes, in tree order, two levels deep.
	var refSections []*Page
	var walkList func(nodes []*resolve.Node, parent *Page, depth int)
	walk := func(n *resolve.Node, parent *Page, depth int) { walkList(n.Children, parent, depth) }
	walkList = func(nodes []*resolve.Node, parent *Page, depth int) {
		for _, c := range nodes {
			if !s.inTree(c) && !s.underImported(c) {
				if s.leadsToImported(c) {
					walk(c, parent, depth)
				}
				continue
			}
			k := s.kindPath(c)
			isSection := k == "doc.section" || pageKinds[k] || s.authored(c) || k == "" && c.Shape == resolve.ShapeScoped && s.hasDocs(c)
			if !isSection || !s.isPageNode(c, depth) {
				if c.Shape == resolve.ShapeScoped && k == "" && depth == 0 || depth == 0 && resolve.IsPackageNode(c) || s.imported[c] {
					// A folder scope or a package node, such as a spec
					// package's, holds sections of its own.
					walk(c, parent, depth)
				}
				continue
			}
			layout := s.layoutOf(c, "section")
			area := docs
			if parent != nil {
				area = parent.Area
			}
			p := &Page{Node: c, File: s.fileFor(c), Title: displayName(s, c), Layout: layout, Area: area, Parent: parent}
			s.add(p)
			switch {
			case layout == "api" && parent == nil:
				// A section in the API reference's layout is a group of
				// the reference, as an api is.
				p.Area = ref
				refSections = append(refSections, p)
			case parent == nil:
				docs.Pages = append(docs.Pages, p)
			default:
				parent.Children = append(parent.Children, p)
			}
			if layout == "changelog" {
				// A changelog's entries render on its own page.
				continue
			}
			walk(c, p, depth+1)
		}
	}
	walk(s.Tree.Root, nil, 0)
	// The areas on imported packages, from the node each names.
	walkList(s.importedRoots, nil, 0)

	// The API reference: the sections in its layout, each api with its
	// ops, then types, lifecycles and errors.
	for _, p := range refSections {
		ref.Groups = append(ref.Groups, NavGroup{Title: p.Title, Pages: append([]*Page{p}, p.Children...)})
	}
	apiGroup := map[*resolve.Node]int{}
	for _, a := range s.apis {
		p := &Page{Node: a, File: s.fileFor(a), Title: displayName(s, a), Layout: "api", Area: ref}
		s.add(p)
		g := NavGroup{Title: p.Title, Pages: []*Page{p}}
		for _, op := range a.Children {
			if s.kindPath(op) != "types.op" {
				continue
			}
			m, _ := httpRoute(s, op)
			if m == "" && wsRoute(s, op) != "" {
				m = "WS"
			}
			if m == "" {
				m = s.navMethod(op)
			}
			q := &Page{Node: op, File: s.fileFor(op), Title: displayName(s, op), Layout: "op", Area: ref, Parent: p, Method: m, BindMethods: s.bindMethods(op, m)}
			s.add(q)
			p.Children = append(p.Children, q)
			g.Pages = append(g.Pages, q)
		}
		g.Pages = g.Pages[1:]
		g.Title = p.Title
		ref.Groups = append(ref.Groups, NavGroup{Title: g.Title, Pages: append([]*Page{p}, g.Pages...)})
		apiGroup[a] = len(ref.Groups) - 1
	}
	typeGroupAt := func(title string, nodes []*resolve.Node, at int) {
		if len(nodes) == 0 {
			return
		}
		g := NavGroup{Title: title}
		sorted := append([]*resolve.Node(nil), nodes...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
		for _, t := range sorted {
			p := &Page{Node: t, File: s.fileFor(t), Title: t.Name, Layout: "type", Area: ref}
			s.add(p)
			g.Pages = append(g.Pages, p)
		}
		if at < 0 || at >= len(ref.Groups) {
			ref.Groups = append(ref.Groups, g)
			return
		}
		ref.Groups = append(ref.Groups[:at+1], append([]NavGroup{g}, ref.Groups[at+1:]...)...)
	}
	typeGroup := func(title string, nodes []*resolve.Node) { typeGroupAt(title, nodes, -1) }
	// An api's own types go in its group, after its ops.
	apiTypes := func(a *resolve.Node, nodes []*resolve.Node) {
		sorted := append([]*resolve.Node(nil), nodes...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
		g := &ref.Groups[apiGroup[a]]
		for _, t := range sorted {
			p := &Page{Node: t, File: s.fileFor(t), Title: t.Name, Layout: "type", Area: ref}
			s.add(p)
			g.Types = append(g.Types, p)
		}
	}
	// Each api's types right after its ops, each type under the first api
	// that names it, so an HTTP api's types and an RPC service's messages
	// never share a group; the types no api names group by their scope.
	byAPI := map[*resolve.Node][]*resolve.Node{}
	claimed := map[*resolve.Node]bool{}
	isType := map[*resolve.Node]bool{}
	for _, t := range s.types {
		isType[t] = true
	}
	for _, a := range s.apis {
		for _, t := range s.apiTypes(a) {
			if isType[t] && !claimed[t] {
				claimed[t] = true
				byAPI[a] = append(byAPI[a], t)
			}
		}
	}
	var rest []*resolve.Node
	for _, t := range s.types {
		if !claimed[t] {
			rest = append(rest, t)
		}
	}
	if len(s.apis) > 1 || len(s.apis) == 1 && len(rest) > 0 {
		// The types no api names follow the last api of the scope that
		// declares them.
		lastAPI := map[*resolve.Node]*resolve.Node{}
		for _, a := range s.apis {
			lastAPI[a.Parent] = a
		}
		extra := map[*resolve.Node][]*resolve.Node{}
		var left []*resolve.Node
		for _, t := range rest {
			if a := lastAPI[t.Parent]; a != nil && t.Parent != s.Tree.Root {
				extra[a] = append(extra[a], t)
				continue
			}
			left = append(left, t)
		}
		rest = left
		// Insert from the last api back, so earlier groups keep their place:
		// a scope's own types under the scope's name after its last api.
		for i := len(s.apis) - 1; i >= 0; i-- {
			a := s.apis[i]
			if len(extra[a]) > 0 {
				typeGroupAt(displayName(s, a.Parent), extra[a], apiGroup[a])
			}
			apiTypes(a, byAPI[a])
		}
	} else {
		rest = s.types
	}
	// Types from more than one scope group by the scope that declares
	// them.
	var scopes []*resolve.Node
	byScope := map[*resolve.Node][]*resolve.Node{}
	for _, t := range rest {
		if _, ok := byScope[t.Parent]; !ok {
			scopes = append(scopes, t.Parent)
		}
		byScope[t.Parent] = append(byScope[t.Parent], t)
	}
	if len(scopes) > 1 || len(scopes) == 1 && len(s.apis) > 1 {
		for _, sc := range scopes {
			title := label("docs.nav.types")
			if sc != nil && sc != s.Tree.Root && sc.Name != "" {
				title = displayName(s, sc)
			}
			typeGroup(title, byScope[sc])
		}
	} else {
		typeGroup(label("docs.nav.types"), rest)
	}
	typeGroup(label("docs.nav.errors"), s.errors)
	if len(s.formats) > 0 {
		// Each format with its CDDL, after the types it gives a wire form.
		g := NavGroup{Title: label("docs.nav.formats")}
		for _, f := range s.formats {
			p := &Page{Node: f, File: s.fileFor(f), Title: f.Name, Layout: "type", Area: ref}
			s.add(p)
			g.Pages = append(g.Pages, p)
		}
		ref.Groups = append(ref.Groups, g)
	}
	s.referenceParts(docs, ref)

	// The pages of the whole site: one small group at the bottom of every
	// area's sidebar.
	if s.hasFeatures() {
		p := &Page{File: "_features.html", Title: label("docs.page.features"), Layout: "features"}
		s.Pages = append(s.Pages, p)
		s.sitePages = append(s.sitePages, p)
	}
	if len(s.diagnostics) > 0 {
		p := &Page{File: "_diagnostics.html", Title: label("docs.page.errors"), Layout: "diagnostics"}
		s.Pages = append(s.Pages, p)
		s.sitePages = append(s.sitePages, p)
	}
	if len(s.terms) > 0 {
		p := &Page{File: "_glossary.html", Title: label("docs.page.glossary"), Layout: "glossary"}
		s.add(p)
		s.sitePages = append(s.sitePages, p)
		for _, t := range s.terms {
			if s.anchorOf[t] == nil {
				s.anchorOf[t] = p
			}
		}
	}
	if len(s.Opts.Releases) > 0 {
		p := &Page{File: "_releases.html", Title: label("docs.page.releases"), Layout: "releases"}
		s.Pages = append(s.Pages, p)
		s.sitePages = append(s.sitePages, p)
	}
	if s.gaps = s.gapGroups(); len(s.gaps) > 0 {
		p := &Page{File: "_gaps.html", Title: label("docs.page.gaps"), Layout: "gaps"}
		s.Pages = append(s.Pages, p)
		s.sitePages = append(s.sitePages, p)
	}

	// Every other node is shown on the page of its nearest ancestor that
	// has one.
	s.walk(func(n *resolve.Node) {
		if s.anchorOf[n] != nil || !s.own(n) || s.hidden(n) {
			return
		}
		for a := n.Parent; a != nil; a = a.Parent {
			if p := s.pageOf[a]; p != nil {
				s.anchorOf[n] = p
				return
			}
		}
		s.anchorOf[n] = s.Home
	})
	// Terms inside sections stay on their section's page; the glossary
	// repeats them with links back.
	for _, t := range s.terms {
		for a := t.Parent; a != nil; a = a.Parent {
			if p := s.pageOf[a]; p != nil && p != s.Home {
				s.anchorOf[t] = p
				break
			}
		}
	}

	s.arrangeAreas(docs, ref)

	// Previous and next follow the navigation order of each area; the
	// site's pages close the home's area.
	for _, a := range s.Areas {
		var order []*Page
		seen := map[*Page]bool{}
		var flat func(ps []*Page)
		flat = func(ps []*Page) {
			for _, p := range ps {
				if seen[p] {
					// A group can list a page and its children both, as
					// an api's group lists its ops.
					continue
				}
				seen[p] = true
				order = append(order, p)
				flat(p.Children)
			}
		}
		flat(a.Pages)
		for _, g := range a.Groups {
			if g.Head != nil {
				flat([]*Page{g.Head})
			}
			flat(g.Pages)
			flat(g.Types)
		}
		if a == s.Home.Area {
			flat(s.sitePages)
		}
		for i, p := range order {
			if i > 0 {
				p.prev = order[i-1]
			}
			if i+1 < len(order) {
				p.next = order[i+1]
			}
		}
	}
}

func (s *Site) add(p *Page) {
	s.Pages = append(s.Pages, p)
	if p.Node != nil {
		s.pageOf[p.Node] = p
		s.anchorOf[p.Node] = p
	}
}

// title is the site's name.
func (s *Site) title() string {
	if s.Opts.Title != "" {
		return s.Opts.Title
	}
	for _, c := range s.Tree.Root.Children {
		if s.own(c) && c.Name != "" && s.kindPath(c) == "impl.project" {
			return displayName(s, c)
		}
	}
	if pk := s.homeNode(); pk != s.Tree.Root {
		return displayName(s, pk)
	}
	for _, c := range s.Tree.Root.Children {
		if s.own(c) && s.kindPath(c) == "doc.section" {
			return displayName(s, c)
		}
	}
	if s.Tree.Entry != nil {
		id := string(s.Tree.Entry.ID)
		parts := strings.Split(strings.TrimSuffix(id, "/index.heron"), "/")
		return sentenceCase(parts[len(parts)-1])
	}
	return "Heron"
}

// PageOf returns the page a node is shown on.
func (s *Site) PageOf(n *resolve.Node) *Page { return s.anchorOf[n] }

// OwnPage returns the page of a node's own, or nil.
func (s *Site) OwnPage(n *resolve.Node) *Page { return s.pageOf[n] }

// PageByFile returns the page with a file name, or nil.
func (s *Site) PageByFile(file string) *Page {
	for _, p := range s.Pages {
		if p.File == file {
			return p
		}
	}
	return nil
}

// href is the link to a page file.
func (s *Site) href(file string) string {
	if s.Opts.Href != nil {
		return s.Opts.Href(file)
	}
	return s.pageLink(file)
}

// Anchor is the id of a node on its page.
func Anchor(n *resolve.Node) string { return n.Path() }

// URL returns the link to a node: its page, and its anchor on that page.
func (s *Site) URL(n *resolve.Node) string {
	if u := s.schemaURL(n); u != "" {
		return u
	}
	if !s.kept(n) || s.anchorOf[n] == nil {
		if u := s.siblingURL(n); u != "" {
			return u
		}
	}
	return s.localURL(n)
}

// localURL is the link to a node within the site's own lens, or "".
func (s *Site) localURL(n *resolve.Node) string {
	if p := s.pageOf[n]; p != nil {
		return s.href(p.File)
	}
	p := s.anchorOf[n]
	if p == nil {
		return ""
	}
	return s.href(p.File) + "#" + strings.ReplaceAll(Anchor(n), "#", "%23")
}

// buildBacklinks records, for every node a path refers to, the nodes the
// references are written in.
func (s *Site) buildBacklinks() {
	s.walk(func(n *resolve.Node) {
		if !s.own(n) {
			return
		}
		for _, site := range append([]resolve.Site{n.Decl}, n.Sites...) {
			if site.N != nil && s.ownerOf[site.N] == nil {
				s.ownerOf[site.N] = n
			}
		}
	})
	seen := map[[2]*resolve.Node]bool{}
	for p, target := range s.Checker.Refs {
		owner := s.owner(p)
		// A value set inside a node, as an example's request, counts as a
		// use by the node that has an anchor.
		for owner != nil && owner.Parent != nil && (owner.Shape == resolve.ShapeSet || owner.Shape == resolve.ShapeValue && !s.isTypeDecl(owner.Parent)) {
			owner = owner.Parent
		}
		if owner == nil || target == nil || owner == target || !s.own(target) {
			continue
		}
		// A reference inside the target's own declaration isn't a use.
		inside := false
		for a := owner; a != nil; a = a.Parent {
			if a == target {
				inside = true
			}
		}
		if inside {
			continue
		}
		k := [2]*resolve.Node{target, owner}
		if seen[k] {
			continue
		}
		seen[k] = true
		s.backlinks[target] = append(s.backlinks[target], owner)
	}
	for _, l := range s.backlinks {
		sort.Slice(l, func(i, j int) bool { return l[i].Path() < l[j].Path() })
	}
}

// owner is the innermost node whose declaration holds a syntax node.
func (s *Site) owner(p *syntax.Node) *resolve.Node {
	for x := p; x != nil; x = x.Parent {
		if n := s.ownerOf[x]; n != nil {
			return n
		}
	}
	return nil
}

// Backlinks returns the nodes that refer to n.
func (s *Site) Backlinks(n *resolve.Node) []*resolve.Node { return s.backlinks[n] }

// homeNode is the node the home page shows: the root, or the package
// node a spec package's tree is written in.
func (s *Site) homeNode() *resolve.Node {
	if s.Config.Subject != nil {
		return s.Config.Subject
	}
	r := s.Tree.Root
	if len(r.Prose) > 0 {
		return r
	}
	var pkg *resolve.Node
	for _, c := range r.Children {
		if !s.own(c) || s.unrendered(c) || c == s.Config.Node {
			continue
		}
		if !resolve.IsPackageNode(c) || pkg != nil {
			return r
		}
		pkg = c
	}
	if pkg == nil {
		return r
	}
	return pkg
}

// isIntent reports whether a node is in the intent layer, as a goal is.
func (s *Site) isIntent(n *resolve.Node) bool {
	return n != nil && specmodel.LayerOf(s.Checker, n) == specmodel.Intent
}
