package docs

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aiviarium/heron/internal/core/ast"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// Config is what a tree's `site { … }` block (std/site) sets: the theme,
// the layout of each section, and the slots.
type Config struct {
	// Node is the docs node, or nil when the tree doesn't import std/site.
	Node *resolve.Node
	// Theme is the theme package as written, such as
	// "npm:@acme/heron-theme@2" or "./theme".
	Theme string
	// ThemeDir is the folder of the file that names the theme, which a
	// relative theme and node_modules are found from.
	ThemeDir string
	// Layouts maps a section, api or scope to the layout its page takes.
	Layouts map[*resolve.Node]string
	Slots   []*Slot
	// Depth is how many levels of sections get pages of their own.
	Depth int
	// URLs is the docs block's urls: URLsClean or URLsFiles.
	URLs string
	// URL is the site block's url, ending in "/", or "".
	URL string
	// NoReference is set where the site block sets reference = false.
	NoReference bool
	// Schema are the imported packages the schema reference lists beside
	// the tree's own, as the site block's schema names them: import paths,
	// as "std/doc", or prefixes ending in "*", as "std/*".
	Schema []string
	// Image is the social image's path on disk, or "".
	Image string
	// Subject is the imported package the site presents, or nil.
	Subject *resolve.Node
	// Areas are the docs block's `area(…)` nodes, in the order written.
	Areas []*AreaDecl
	// Mounts are the site block's `mount(path, entry)` nodes.
	Mounts []MountDecl
}

// MountDecl is a `mount(path, entry)`: the site at Entry, on disk, built
// into the folder Path.
type MountDecl struct {
	Path, Entry string
}

// AreaDecl is an `area(node, more…)` of the docs block: top-level nodes
// with a site area of their own, offered as a tab in the top bar, in the
// menu of the `group(…)` it's in, or, with `<menu>`, in the area switcher
// at the top of the sidebar.
type AreaDecl struct {
	// Node is the first node it names, and Nodes every one, Node first.
	Node  *resolve.Node
	Nodes []*resolve.Node
	Menu  bool
	// Title, Icon and Description are the area's own `title`, `icon` and
	// `description`, or "".
	Title, Icon, Description string
	// Group is the `group(…)` it's written in, or nil.
	Group *GroupDecl
}

// GroupDecl is a `group(title)` of the docs block: an entry of the top bar
// that opens a menu of the areas written in it.
type GroupDecl struct {
	Title string
}

// Slot is a `slot(name, of?)` of the docs block: components a place shows.
type Slot struct {
	Name string
	// Of is the kind path whose renderer the slot is in, or "" for a
	// place on every page.
	Of   string
	Node *resolve.Node
}

// Layouts a `layout(name)` can choose; "docs" is the default section
// layout.
var layoutNames = map[string]string{
	"docs":      "section",
	"section":   "section",
	"api":       "api",
	"changelog": "changelog",
	"landing":   "landing",
}

// Slot places on every page; a kind's slots are "before", "after" and any
// name its renderer places with Ctx.Slot.
var pageSlots = map[string]bool{"header": true, "sidebar": true, "before": true, "after": true}

// readConfig reads the docs node of a tree.
func (s *Site) readConfig() {
	s.Config = Config{Layouts: map[*resolve.Node]string{}, Depth: 2}
	defer func() {
		if s.Config.URL == "" && s.Opts.URL != "" {
			s.Config.URL = strings.TrimSuffix(s.Opts.URL, "/") + "/"
		}
	}()
	d := s.Tree.Root.Child("site")
	if d == nil || s.kindPath(d) != "site.config" {
		return
	}
	s.Config.Node = d
	for _, c := range d.Children {
		switch {
		case c.Name == "theme" && c.Value != nil:
			s.Config.Theme, _ = resolve.StringValue(c.Value.Syntax())
			if c.Decl.File != nil {
				s.Config.ThemeDir = c.Decl.File.ID.Dir()
			}
		case c.Name == "urls" && c.Value != nil:
			s.Config.URLs, _ = resolve.StringValue(c.Value.Syntax())
		case c.Name == "reference" && c.Value != nil:
			s.Config.NoReference = strings.TrimSpace(c.Value.Syntax().Text()) == "false"
		case c.Name == "schema" && c.Value != nil:
			if arr, ok := c.Value.(ast.ArrayExpr); ok {
				for _, e := range arr.Exprs() {
					if v, ok := resolve.StringValue(e.Syntax()); ok && v != "" {
						s.Config.Schema = append(s.Config.Schema, v)
					}
				}
			}
		case c.Name == "url" && c.Value != nil:
			if u, _ := resolve.StringValue(c.Value.Syntax()); u != "" {
				s.Config.URL = strings.TrimSuffix(u, "/") + "/"
			}
		case c.Name == "image" && c.Value != nil && c.Decl.File != nil:
			if p, _ := resolve.StringValue(c.Value.Syntax()); p != "" {
				s.Config.Image = filepath.Join(c.Decl.File.ID.Dir(), p)
			}
		case c.Name == "subject" && c.Value != nil:
			s.Config.Subject = s.refTarget(c.Value.Syntax(), c.Decl)
		case c.Name == "depth" && c.Value != nil:
			if v, err := strconv.Atoi(strings.TrimSpace(c.Value.Syntax().Text())); err == nil && v > 0 {
				s.Config.Depth = v
			}
		case s.kindPath(c) == "site.layout":
			name, _ := argString(kindArgs(c), 0, "name")
			l := layoutNames[name]
			if l == "" {
				continue
			}
			sec := c.Child("sections")
			if sec == nil {
				continue
			}
			arr, ok := sec.Value.(ast.ArrayExpr)
			if !ok {
				continue
			}
			for _, e := range arr.Exprs() {
				if t := s.refTarget(e.Syntax(), sec.ValueSite); t != nil {
					s.Config.Layouts[t] = l
				}
			}
		case s.kindPath(c) == "site.area":
			if a := s.readArea(c); a != nil {
				s.Config.Areas = append(s.Config.Areas, a)
			}
		case s.kindPath(c) == "site.group":
			title, _ := argString(kindArgs(c), 0, "title")
			g := &GroupDecl{Title: title}
			for _, ch := range c.Children {
				if s.kindPath(ch) != "site.area" {
					continue
				}
				if a := s.readArea(ch); a != nil {
					a.Group = g
					s.Config.Areas = append(s.Config.Areas, a)
				}
			}
		case s.kindPath(c) == "site.mount":
			args := kindArgs(c)
			path, _ := argString(args, 0, "path")
			entry, _ := argString(args, 1, "entry")
			if path != "" && entry != "" && c.Decl.File != nil {
				s.Config.Mounts = append(s.Config.Mounts, MountDecl{Path: strings.Trim(path, "/"), Entry: filepath.Join(c.Decl.File.ID.Dir(), entry)})
			}
		case s.kindPath(c) == "site.slot":
			args := kindArgs(c)
			name, _ := argString(args, 0, "name")
			sl := &Slot{Name: name, Node: c}
			if e := namedArg(args, "of"); e != nil {
				if k := s.refTarget(e.Syntax(), c.Decl); k != nil {
					sl.Of = k.Path()
				}
			}
			if name == "" || sl.Of == "" && !pageSlots[name] {
				continue
			}
			s.Config.Slots = append(s.Config.Slots, sl)
		}
	}
}

// readArea reads an `area(node, more…)` of the docs block, or returns nil
// when it names no node.
func (s *Site) readArea(c *resolve.Node) *AreaDecl {
	args := kindArgs(c)
	a := &AreaDecl{Menu: hasFlagName(kindFlags(c), "menu")}
	add := func(e ast.Expr) {
		if e == nil {
			return
		}
		if t := s.refTarget(e.Syntax(), c.Decl); t != nil {
			a.Nodes = append(a.Nodes, t)
		}
	}
	add(namedArg(args, "node"))
	if args.N != nil {
		for _, x := range args.Args() {
			switch x := x.(type) {
			case ast.PositionalArg:
				add(x.Expr())
			case ast.NamedArg:
				if id := x.Ident(); id != nil && id.Text == "more" {
					if arr, ok := x.Expr().(ast.ArrayExpr); ok {
						for _, e := range arr.Exprs() {
							add(e)
						}
					} else {
						add(x.Expr())
					}
				}
			}
		}
	}
	if len(a.Nodes) == 0 {
		return nil
	}
	a.Node = a.Nodes[0]
	for _, ch := range c.Children {
		if ch.Value == nil {
			continue
		}
		switch ch.Name {
		case "title":
			a.Title, _ = resolve.StringValue(ch.Value.Syntax())
		case "icon":
			a.Icon, _ = resolve.StringValue(ch.Value.Syntax())
		case "description":
			a.Description, _ = resolve.StringValue(ch.Value.Syntax())
		}
	}
	return a
}

// layoutOf returns the layout a section's page takes: its own from the
// docs block, or that of the nearest ancestor that sets one.
func (s *Site) layoutOf(n *resolve.Node, def string) string {
	if l := s.Config.Layouts[n]; l != "" {
		return l
	}
	return def
}

// slots returns the slots of a name: a page's (of "") or a kind's.
func (s *Site) slots(name, of string) []*Slot {
	var out []*Slot
	for _, sl := range s.Config.Slots {
		if sl.Name == name && sl.Of == of {
			out = append(out, sl)
		}
	}
	return out
}

// slotHTML renders the components of the slots of a name, each through
// the renderer of its kind, wrapped in an element the theme can place.
func (s *Site) slotHTML(c *Ctx, name, of string) string {
	ss := s.slots(name, of)
	if len(ss) == 0 {
		return ""
	}
	d := s.newCtx(nil, nil, 3)
	if c != nil {
		d = c.at(nil, c.Level+1)
		d.out = &strings.Builder{}
	}
	cls := "slot slot-" + attr(name)
	d.W(`<div class="`, cls, `"`)
	if of != "" {
		d.W(` data-of="`, attr(of), `"`)
	}
	d.W(`>`)
	for _, sl := range ss {
		if h := s.proseHTML(sl.Node); h != "" {
			d.W(`<div class="prose">`, h, `</div>`)
		}
		for _, ch := range sl.Node.Children {
			if ch.Shape == resolve.ShapeSet || ch.Shape == resolve.ShapeValue {
				continue
			}
			if err := d.at(ch, d.Level).render(); err != nil {
				d.W(`<span class="ref-broken">`, esc(err.Error()), `</span>`)
			}
		}
	}
	d.W(`</div>`)
	return d.out.String()
}

// inConfig reports whether a node is written inside the docs block.
func (s *Site) inConfig(n *resolve.Node) bool {
	if s.Config.Node == nil {
		return false
	}
	for x := n; x != nil; x = x.Parent {
		if x == s.Config.Node {
			return true
		}
	}
	return false
}

func hasFlagName(flags []string, name string) bool {
	for _, f := range flags {
		if f == name {
			return true
		}
	}
	return false
}

// positionalArg is the expression of an argument by its position, or nil.
func positionalArg(args ast.Args, index int) ast.Expr {
	if args.N == nil {
		return nil
	}
	pos := 0
	for _, a := range args.Args() {
		if pa, ok := a.(ast.PositionalArg); ok {
			if pos == index {
				return pa.Expr()
			}
			pos++
		}
	}
	return nil
}
