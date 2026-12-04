package docs

import (
	"strings"

	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/lens"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// A site renders one lens of the tree: what the lens hides has no page,
// no anchor and no search entry, what it sums up renders as one line, and
// a link to a node the lens hides goes to the first lens that shows it.

// lensOf is the lens a site renders; nil renders everything, as explore.
func (s *Site) lensOf() *lens.Lens { return s.Opts.Lens }

// explore reports whether the site shows everything.
func (s *Site) explore() bool { return s.Opts.Lens.Explore() }

// mode is how the site's lens renders a node by its own kind and @lens.
func (s *Site) mode(n *resolve.Node) lens.Mode {
	if s.explore() || n == nil {
		return lens.Show
	}
	if m, ok := s.modes[n]; ok {
		return m
	}
	m := s.Opts.Lens.Mode(s.Checker, n)
	s.modes[n] = m
	return m
}

// marked reports whether the lens marks on and above a node leave it,
// with its subtree, out of the lens.
func (s *Site) marked(n *resolve.Node) bool {
	if s.explore() || n == nil {
		return false
	}
	return s.Opts.Lens.Marked(s.Checker, n)
}

// kept reports whether the lens renders a node itself, in full or as a
// summary line.
func (s *Site) kept(n *resolve.Node) bool { return s.mode(n) != lens.Hide }

// placed reports whether a node has a place in the lens: it's kept, or it
// holds a node that is, and then shows as that node's heading and page
// without its own prose.
func (s *Site) placed(n *resolve.Node) bool {
	if s.explore() || n == nil {
		return true
	}
	if v, ok := s.places[n]; ok {
		return v
	}
	s.places[n] = false
	v := false
	if !s.marked(n) {
		if s.kept(n) && !s.isContainer(n) {
			v = true
		} else if s.kept(n) && s.ownProseShown(n) {
			v = true
		} else {
			for _, ch := range n.Children {
				if s.unrendered(ch) || !s.own(ch) {
					continue
				}
				if s.placed(ch) {
					v = true
					break
				}
			}
		}
	}
	s.places[n] = v
	return v
}

// isContainer reports whether a node is a section or a folder scope: a
// node the lens shows only when it shows something of it, its prose or a
// node below it.
func (s *Site) isContainer(n *resolve.Node) bool {
	k := s.kindPath(n)
	return k == "doc.section" || k == "spec.feature" || k == "" && n.Shape == resolve.ShapeScoped
}

// ownProseShown reports whether a node's own text shows in the lens.
func (s *Site) ownProseShown(n *resolve.Node) bool {
	if len(n.Docs) > 0 {
		return true
	}
	for _, p := range n.Prose {
		if s.runShown(n, p) {
			return true
		}
	}
	return false
}

// hidden reports whether a node has no place in the lens.
func (s *Site) hidden(n *resolve.Node) bool { return !s.placed(n) }

// summarized reports whether the lens sums a node up in one line.
func (s *Site) summarized(n *resolve.Node) bool { return s.mode(n) == lens.Summarize }

// runShown reports whether one prose run of a node shows in the lens: a
// run marked for the lens shows, one marked for others doesn't, and an
// unmarked one shows with its node when the lens keeps the node.
func (s *Site) runShown(n *resolve.Node, site resolve.Site) bool {
	if s.explore() {
		return true
	}
	r := lens.ProseRestriction(s.Checker, site)
	if r != nil {
		return s.Opts.Lens.Allows(r) && (n == nil || !s.marked(n))
	}
	return n == nil || s.kept(n)
}

// authored reports whether a node is a guide, how-to, concept or tutorial.
func (s *Site) authored(n *resolve.Node) bool { return lens.IsAuthored(s.Checker, n) }

// hasContent reports whether a node has a place in the lens.
func (s *Site) hasContent(n *resolve.Node) bool { return s.placed(n) }

// lensTag is the title of the lens a link leads to, when it's another.
func (s *Site) lensTag(n *resolve.Node) string {
	if s.lenses == nil || s.kept(n) && s.anchorOf[n] != nil {
		return ""
	}
	if o := s.siblingFor(n); o != nil {
		return o.Opts.Lens.Title
	}
	return ""
}

// lensRel is the path from one lens's folder to another's: up to the
// site's root, then down into the other's prefix.
func lensRel(from, to *lens.Lens) string {
	var b strings.Builder
	if from != nil && from.Prefix != "" {
		for range strings.Split(from.Prefix, "/") {
			b.WriteString("../")
		}
	}
	if to != nil && to.Prefix != "" {
		b.WriteString(to.Prefix + "/")
	}
	return b.String()
}

// siblingFor is the first other lens of the site's list that renders a
// node itself.
func (s *Site) siblingFor(n *resolve.Node) *Site {
	if s.lenses == nil {
		return nil
	}
	for _, o := range s.lenses.ordered {
		if o != s && o.anchorOf[n] != nil && o.kept(n) {
			return o
		}
	}
	return nil
}

// siblingURL is the link to a node the site's lens leaves out, in the
// first lens of the site's list that renders it.
func (s *Site) siblingURL(n *resolve.Node) string {
	if o := s.siblingFor(n); o != nil {
		return lensRel(s.Opts.Lens, o.Opts.Lens) + o.localURL(n)
	}
	return ""
}

// lensHref is the link from a page to the same place in another lens:
// the node's page there, the page it's shown on, a gathered page of the
// same name, or that lens's home.
func (s *Site) lensHref(p *Page, o *Site) string {
	rel := lensRel(s.Opts.Lens, o.Opts.Lens)
	if p.Node != nil && p != s.Home {
		if u := o.localURL(p.Node); u != "" {
			return rel + u
		}
		for a := p.Node.Parent; a != nil; a = a.Parent {
			if q := o.pageOf[a]; q != nil && q != o.Home {
				return rel + o.href(q.File)
			}
		}
	}
	if q := o.PageByFile(p.File); q != nil {
		return rel + o.href(q.File)
	}
	return rel + o.href(o.Home.File)
}

// Lenses is every lens of a site, each rendered as a site of its own from
// the same tree, so a page can switch lens and a link can go to a lens
// that shows what this one hides.
type Lenses struct {
	Model *lens.Site
	// sites has the default lens first; ordered is the docs block's
	// order, which the switcher and cross-lens links follow.
	sites   []*Site
	ordered []*Site
}

// Sites returns the lens sites, the default one first.
func (l *Lenses) Sites() []*Site { return l.sites }

// Default returns the site of the default lens.
func (l *Lenses) Default() *Site { return l.sites[0] }

// Warnings returns site-configuration warnings across the site's lenses,
// once per unclaimed section.
func (l *Lenses) Warnings() diag.List {
	var out diag.List
	seen := map[*resolve.Node]bool{}
	for _, s := range l.sites {
		for _, n := range s.unclaimed {
			if seen[n] || s.Config.Node == nil {
				continue
			}
			seen[n] = true
			out.Add(s.unclaimedDiag(n))
		}
	}
	return out
}

// NewLenses prepares a site per lens the tree's docs block chooses, the
// default one first; without a choice, explore alone.
func NewLenses(t *resolve.Tree, c *types.Checker, opts Options) *Lenses {
	model := lens.SiteOf(t, c)
	ls := &Lenses{Model: model}
	order := []*lens.Lens{model.Default}
	for _, l := range model.Lenses {
		if l != model.Default {
			order = append(order, l)
		}
	}
	byLens := map[*lens.Lens]*Site{}
	for _, l := range order {
		o := opts
		o.Lens = l
		o.Assets = lensRel(l, nil) + "_assets/"
		o.Data = "data.js"
		s := New(t, c, o)
		s.lenses = ls
		ls.sites = append(ls.sites, s)
		byLens[l] = s
	}
	for _, l := range model.Lenses {
		ls.ordered = append(ls.ordered, byLens[l])
	}
	return ls
}

// Files renders every lens: the default one at the root with the shared
// assets, each other under its prefix with its own search index.
func (l *Lenses) Files() ([]File, error) {
	var out []File
	for i, s := range l.sites {
		files, err := s.files(i == 0)
		if err != nil {
			return nil, err
		}
		pre := ""
		if s.Opts.Lens != nil && s.Opts.Lens.Prefix != "" {
			pre = s.Opts.Lens.Prefix + "/"
		}
		for _, f := range files {
			f.Path = pre + f.Path
			out = append(out, f)
		}
	}
	return append(out, l.crawlFiles()...), nil
}

// markTags are the titles of the lenses a mark names, as explore shows
// them beside a marked node or prose run.
func (s *Site) markTags(r []*resolve.Node) string {
	if !s.explore() || r == nil || s.single() {
		return ""
	}
	var b strings.Builder
	for _, l := range r {
		b.WriteString(` <span class="lens-mark">` + esc(lens.Read(s.Checker, l).Title) + `</span>`)
	}
	return b.String()
}

// single reports whether the site builds one lens alone, as a tree that
// chooses none does: its pages read as they did before lenses, without
// the kinds and marks explore names beside a node to tell lenses apart.
func (s *Site) single() bool { return s.lenses == nil || len(s.lenses.sites) < 2 }

// kindTag is a node's lens marks beside its name, in explore. Its kind is
// its icon, before the name.
func (s *Site) kindTag(n *resolve.Node) string {
	if !s.explore() || n == nil || s.Opts.Lens == nil || s.single() {
		return ""
	}
	return s.markTags(lens.Restriction(s.Checker, n))
}
