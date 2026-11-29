// Package permit decides what a tree's code may reach when heron run runs
// it: the programs run starts and the files read and write touch. Grants
// come only from the person running it, through --allow, HERON_ALLOW, the
// permissions file in their configuration folder, or an answer on the
// terminal, never from the tree, so running a task in a repository just
// pulled reaches only what they allowed.
package permit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/eval"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

// EnvVar holds grants, comma-separated.
const EnvVar = "HERON_ALLOW"

// ConfigDirVar names the configuration folder in place of the user's.
const ConfigDirVar = "HERON_CONFIG_DIR"

// Grant is one thing allowed: an access and its target, as in run:pnpm.
// An Access of "*" allows everything; a Target of "*" any target.
type Grant struct {
	Access string
	Target string
}

func (g Grant) String() string {
	if g.Access == "*" {
		return "*"
	}
	return g.Access + ":" + g.Target
}

// Parse reads one grant.
func Parse(s string) (Grant, error) {
	s = strings.TrimSpace(s)
	if s == "*" {
		return Grant{Access: "*", Target: "*"}, nil
	}
	a, t, ok := strings.Cut(s, ":")
	switch {
	case !ok || t == "":
		return Grant{}, fmt.Errorf("grant %q isn't access:target, as in run:pnpm", s)
	case a != string(eval.AccessRun) && a != string(eval.AccessRead) && a != string(eval.AccessWrite) && a != string(eval.AccessNet):
		return Grant{}, fmt.Errorf("grant %q: the access is run, read, write or net", s)
	}
	return Grant{Access: a, Target: t}, nil
}

// ParseList reads comma-separated grants, skipping empty ones.
func ParseList(s string) ([]Grant, error) {
	var out []Grant
	for _, part := range strings.Split(s, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		g, err := Parse(part)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

// File is the permissions file: permissions.heron in HERON_CONFIG_DIR, or
// in heron's folder of the user's configuration.
func File() string {
	dir := os.Getenv(ConfigDirVar)
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(base, "heron")
	}
	return filepath.Join(dir, "permissions.heron")
}

// ReadFile reads the grants a permissions file lists for a project's root
// and for "*". A file that doesn't exist lists none.
//
//	projects.{
//	  "/home/sam/work/petstore" = ["run:pnpm", "run:sh"]
//	  "*" = ["run:git"]
//	}
func ReadFile(file, root string) ([]Grant, error) {
	all, err := readAll(file)
	if err != nil {
		return nil, err
	}
	root = real(root)
	var out []Grant
	for _, e := range all {
		if e.key == "*" || real(expand(e.key, "")) == root {
			out = append(out, e.grants...)
		}
	}
	return out, nil
}

type entry struct {
	key    string
	grants []Grant
}

func readAll(file string) ([]entry, error) {
	if file == "" {
		return nil, nil
	}
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	id, err := resolve.Canonical(file)
	if err != nil {
		return nil, err
	}
	res := check.NewSession().Check(id)
	if res.Diags.HasErrors() {
		for _, d := range res.Diags {
			return nil, fmt.Errorf("%s doesn't check: %s", file, d.Message)
		}
	}
	n := res.Tree.Find("projects")
	if n == nil {
		return nil, nil
	}
	m := eval.New(res.Tree, res.Checker, registry.New(), eval.Caps{})
	var out []entry
	for _, c := range n.Children {
		v, err := m.Value(context.Background(), c)
		if err != nil {
			return nil, fmt.Errorf("%s: projects.%q: %w", file, c.Name, err)
		}
		list, ok := eval.Plain(v).([]any)
		if !ok {
			return nil, fmt.Errorf("%s: projects.%q isn't a list of grants", file, c.Name)
		}
		e := entry{key: c.Name}
		for _, x := range list {
			s, _ := x.(string)
			g, err := Parse(s)
			if err != nil {
				return nil, fmt.Errorf("%s: projects.%q: %w", file, c.Name, err)
			}
			e.grants = append(e.grants, g)
		}
		out = append(out, e)
	}
	return out, nil
}

// Remember adds a grant for a project's root to a permissions file,
// making the file when there's none. The file is written again from its
// entries, so comments in it aren't kept.
func Remember(file, root string, g Grant) error {
	if file == "" {
		return errors.New("there's no configuration folder to keep the permissions file in")
	}
	all, err := readAll(file)
	if err != nil {
		return err
	}
	root = real(root)
	i := -1
	for j, e := range all {
		if e.key != "*" && real(expand(e.key, "")) == root {
			i = j
		}
	}
	if i < 0 {
		all = append(all, entry{key: root})
		i = len(all) - 1
	}
	for _, have := range all[i].grants {
		if have == g {
			return nil
		}
	}
	all[i].grants = append(all[i].grants, g)
	var b strings.Builder
	b.WriteString("// What each project's tasks may reach beyond its own files, by the\n")
	b.WriteString("// project's root; \"*\" is every project. heron run's \"always\" answers\n")
	b.WriteString("// add to it, and it's yours to edit.\n")
	b.WriteString("projects.{\n")
	for _, e := range all {
		var gs []string
		for _, g := range e.grants {
			gs = append(gs, strconv.Quote(g.String()))
		}
		fmt.Fprintf(&b, "  %s = [%s]\n", strconv.Quote(e.key), strings.Join(gs, ", "))
	}
	b.WriteString("}\n")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// Policy is the permit of one run: the project's own files, less its .git
// folder, and what the grants allow.
type Policy struct {
	// Ask, when set, asks the person about a missing grant and reports
	// whether they allowed it; a yes holds for the rest of the run.
	Ask func(g Grant) bool
	// Hint is how to give a grant, added to a denial's message.
	Hint string

	root    string
	home    string
	grants  []Grant
	allowed map[Grant]bool
}

// New returns the policy for a project root and its grants.
func New(root string, grants []Grant) *Policy {
	home, _ := os.UserHomeDir()
	p := &Policy{root: real(root), home: home, allowed: map[Grant]bool{}}
	for _, g := range grants {
		if g.Access == string(eval.AccessRead) || g.Access == string(eval.AccessWrite) {
			if g.Target != "*" {
				g.Target = real(expand(g.Target, p.root))
			}
		}
		p.grants = append(p.grants, g)
	}
	return p
}

// Allow implements eval.Permit.
func (p *Policy) Allow(a eval.Access, target string) error {
	want := Grant{Access: string(a), Target: target}
	if a == eval.AccessRead || a == eval.AccessWrite {
		want.Target = real(target)
		if p.own(a, want.Target) {
			return nil
		}
	}
	for _, g := range p.grants {
		if p.covers(g, want) {
			return nil
		}
	}
	shown := want
	if a == eval.AccessRead || a == eval.AccessWrite {
		shown.Target = p.display(want.Target)
	}
	if p.allowed[shown] {
		return nil
	}
	if p.Ask != nil && p.Ask(shown) {
		p.allowed[shown] = true
		return nil
	}
	msg := "not allowed: " + shown.String()
	if p.Hint != "" {
		msg += " (" + p.Hint + ")"
	}
	return errors.New(msg)
}

// own reports whether a path is the project's own to read or write: under
// its root, and for a write outside its .git folder.
func (p *Policy) own(a eval.Access, path string) bool {
	if !within(path, p.root) {
		return false
	}
	return a != eval.AccessWrite || !within(path, filepath.Join(p.root, ".git"))
}

func (p *Policy) covers(g, want Grant) bool {
	switch {
	case g.Access == "*":
		return true
	case g.Access != want.Access:
		return false
	case g.Access == string(eval.AccessRun):
		return g.Target == "*" || g.Target == want.Target
	case g.Access == string(eval.AccessNet):
		return g.Target == "*" || strings.EqualFold(g.Target, want.Target) ||
			strings.HasPrefix(g.Target, "*.") && strings.HasSuffix(strings.ToLower(want.Target), strings.ToLower(g.Target[1:]))
	case g.Target == "*":
		return true
	}
	if !within(want.Target, g.Target) {
		return false
	}
	// A write into .git needs a grant that names .git, not one for a
	// folder around it.
	git := filepath.Join(p.root, ".git")
	return want.Access != string(eval.AccessWrite) || !within(want.Target, git) || within(g.Target, git)
}

// display writes a path as a grant would: from the project's root, or
// from the home folder, when it's under them.
func (p *Policy) display(path string) string {
	if within(path, p.root) {
		if rel, err := filepath.Rel(p.root, path); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	if p.home != "" && within(path, real(p.home)) {
		if rel, err := filepath.Rel(real(p.home), path); err == nil {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return path
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// expand makes a grant's path absolute: ~ is the home folder and a
// relative path starts at root.
func expand(p, root string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) && root != "" {
		p = filepath.Join(root, p)
	}
	return filepath.Clean(p)
}

// real is a path with its symbolic links followed as far as they exist,
// so a link inside the project that points out of it is judged by where
// it points.
func real(p string) string {
	p, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	rest := ""
	for dir := p; ; {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}

// ForProject is the policy for code of the project at root: its own files
// and the grants of allow (each comma-separated), HERON_ALLOW and the
// permissions file, never any file of the tree.
func ForProject(root string, allow []string) (*Policy, error) {
	var grants []Grant
	for _, a := range append(allow, os.Getenv(EnvVar)) {
		gs, err := ParseList(a)
		if err != nil {
			return nil, err
		}
		grants = append(grants, gs...)
	}
	file := File()
	gs, err := ReadFile(file, root)
	if err != nil {
		return nil, err
	}
	p := New(root, append(grants, gs...))
	p.Hint = "pass --allow, set " + EnvVar
	if file != "" {
		p.Hint += " or list it in " + file
	}
	return p, nil
}
