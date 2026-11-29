package docs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/aiviarium/heron/internal/core/eval"
	"github.com/aiviarium/heron/internal/core/eval/host"
	"github.com/aiviarium/heron/internal/core/permit"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
	"github.com/aiviarium/heron/internal/core/types"
)

// Release is one entry of the releases page, as std/docs' Release.
type Release struct {
	Version string `json:"version"`
	Date    string `json:"date,omitempty"`
	URL     string `json:"url,omitempty"`
	Notes   string `json:"notes,omitempty"`
	// Changes are the nodes the release added, changed and removed.
	Changes []Change `json:"changes,omitempty"`
}

// Loaded is what the docs block's loaders returned: the funcs it names as
// versions and releases, run when the site is generated.
type Loaded struct {
	Versions []string  `json:"versions,omitempty"`
	Releases []Release `json:"releases,omitempty"`
	// HasVersions is whether the docs block names a versions loader, so an
	// empty list replaces the builds under v/.
	HasVersions bool `json:"has_versions,omitempty"`
}

// loadersCache keeps the last result of the loaders, used when one fails.
const loadersCache = ".heron/cache/docs-loaders.json"

// RunLoaders runs the funcs the tree's docs block names as versions and
// releases, with the run's real capabilities and what the person running
// it allowed: the project's own files, and HERON_ALLOW and the permissions
// file for anything else. Only the tree's own funcs run, never one of a
// package it imports. When a loader fails, the last result kept in the
// project is used and the failure comes back as a warning; with nothing
// kept, as the error. The result is kept under the project's root, where
// heron serve reads it instead of running the loaders on every edit.
func RunLoaders(ctx context.Context, tree *resolve.Tree, c *types.Checker, r *registry.Registry, dir string) (Loaded, []string, error) {
	var out Loaded
	d := tree.Root.Child("docs")
	if d == nil {
		return out, nil, nil
	}
	fns := map[string]*resolve.Node{}
	site := New(tree, c, Options{Registry: r})
	if site.Config.Node == nil {
		return out, nil, nil
	}
	for _, name := range []string{"versions", "releases"} {
		f := d.Child(name)
		if f == nil || f.Value == nil {
			continue
		}
		fn := site.refTarget(f.Value.Syntax(), f.Decl)
		if fn == nil || !site.inTree(fn) || site.kindPath(fn) != "core.func" {
			return out, nil, fmt.Errorf("docs.%s names no func of the tree", name)
		}
		fns[name] = fn
	}
	if len(fns) == 0 {
		return out, nil, nil
	}
	// The loaders run from the project's root, the entry's folder, wherever
	// the site is written.
	root := dir
	if tree.Entry != nil {
		root = tree.Entry.ID.Dir()
	}
	policy, err := permit.ForProject(root, nil)
	if err != nil {
		return out, nil, err
	}
	m := eval.New(tree, c, r, host.Caps(func(l string) { fmt.Fprintln(os.Stderr, l) }))
	m.Dir = root
	m.Permit = policy
	defer m.Close()

	cached, _ := readLoaded(filepath.Join(root, loadersCache))
	var warnings []string
	fail := func(name string, err error) error {
		if cached == nil {
			return fmt.Errorf("docs.%s: %w", name, err)
		}
		warnings = append(warnings, fmt.Sprintf("docs.%s failed, so the last result is used: %v", name, err))
		return nil
	}
	if fn := fns["versions"]; fn != nil {
		out.HasVersions = true
		v, err := m.Call(ctx, fn, eval.Args{})
		if err == nil {
			out.Versions, err = versionNames(v)
		}
		if err != nil {
			if e := fail("versions", err); e != nil {
				return out, warnings, e
			}
			out.Versions = cached.Versions
		}
	}
	if fn := fns["releases"]; fn != nil {
		v, err := m.Call(ctx, fn, eval.Args{})
		if err == nil {
			out.Releases, err = releases(v)
		}
		if err != nil {
			if e := fail("releases", err); e != nil {
				return out, warnings, e
			}
			out.Releases = cached.Releases
		}
	}
	if len(warnings) == 0 {
		if err := writeLoaded(filepath.Join(root, loadersCache), out); err != nil {
			warnings = append(warnings, "the loaders' result wasn't kept: "+err.Error())
		}
	}
	return out, warnings, nil
}

// versionNames reads a list of Versions, or of version names.
func versionNames(v eval.Value) ([]string, error) {
	l, ok := v.([]eval.Value)
	if !ok {
		return nil, fmt.Errorf("returned %s, not a list of versions", eval.TypeName(v))
	}
	var out []string
	for _, x := range l {
		switch y := x.(type) {
		case string:
			out = append(out, y)
		case *eval.Record:
			name, _ := y.Fields["name"].(string)
			if name == "" {
				return nil, errors.New("a version has no name")
			}
			out = append(out, name)
		default:
			return nil, fmt.Errorf("a version is %s", eval.TypeName(x))
		}
	}
	return out, nil
}

// releases reads a list of Releases.
func releases(v eval.Value) ([]Release, error) {
	l, ok := v.([]eval.Value)
	if !ok {
		return nil, fmt.Errorf("returned %s, not a list of releases", eval.TypeName(v))
	}
	var out []Release
	for _, x := range l {
		var f map[string]eval.Value
		switch y := x.(type) {
		case *eval.Record:
			f = y.Fields
		case map[string]eval.Value:
			f = y
		default:
			return nil, fmt.Errorf("a release is %s", eval.TypeName(x))
		}
		str := func(k string) string {
			if s, ok := f[k].(string); ok {
				return s
			}
			return ""
		}
		r := Release{Version: str("version"), Date: str("date"), URL: str("url"), Notes: str("notes")}
		if l, ok := f["changes"].([]eval.Value); ok {
			for _, x := range l {
				var cf map[string]eval.Value
				switch y := x.(type) {
				case *eval.Record:
					cf = y.Fields
				case map[string]eval.Value:
					cf = y
				default:
					continue
				}
				s := func(k string) string { v, _ := cf[k].(string); return v }
				r.Changes = append(r.Changes, Change{Change: s("change"), Path: s("path"), Kind: s("kind"), Title: s("title")})
			}
		}
		if r.Version == "" {
			return nil, errors.New("a release has no version")
		}
		out = append(out, r)
	}
	return out, nil
}

func readLoaded(file string) (*Loaded, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var l Loaded
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

func writeLoaded(file string, l Loaded) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, append(b, '\n'), 0o644)
}

// CachedLoaded is the last result the loaders of the tree's project kept,
// or nothing.
func CachedLoaded(tree *resolve.Tree) Loaded {
	if tree.Entry == nil {
		return Loaded{}
	}
	l, err := readLoaded(filepath.Join(tree.Entry.ID.Dir(), loadersCache))
	if err != nil {
		return Loaded{}
	}
	return *l
}
