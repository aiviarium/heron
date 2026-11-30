package docs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aiviarium/heron/web/tokens"
)

// ThemeManifest is the file a theme package keeps at its root,
// heron-theme.json. Paths are relative to the package's folder.
type ThemeManifest struct {
	// Extends is the theme this one builds on, as a site's theme is
	// named: "npm:<name>@<major>", or a folder relative to this one. Its
	// fonts, tokens, stylesheets and scripts come first, and this theme's
	// override them; a logo or icon this theme leaves unset is the base's.
	Extends string `json:"extends,omitempty"`
	// Tokens is a token file in web/tokens' format, holding the tokens the
	// theme changes: colours with their dark and light values, and any
	// other group's values.
	Tokens string `json:"tokens,omitempty"`
	// Fonts are the font files the theme ships, declared as @font-face.
	Fonts []ThemeFont `json:"fonts,omitempty"`
	// Logo replaces the mark in the top bar; LogoLight, if set, is its
	// version for the light theme.
	Logo      string `json:"logo,omitempty"`
	LogoLight string `json:"logoLight,omitempty"`
	// Wordmark says the logo holds the site's name, as a lockup does, so
	// the top bar keeps the title for screen readers alone.
	Wordmark bool `json:"wordmark,omitempty"`
	// Icon is the page icon; IconLight, if set, its version for light
	// backgrounds.
	Icon      string `json:"icon,omitempty"`
	IconLight string `json:"iconLight,omitempty"`
	// Lockup is the large logo a home page's heading shows; LockupLight,
	// if set, its version for the light theme.
	Lockup      string `json:"lockup,omitempty"`
	LockupLight string `json:"lockupLight,omitempty"`
	// CSS are stylesheets, in order, bundled with what they @import and
	// the files their url()s name.
	CSS []string `json:"css,omitempty"`
	// Scripts are JavaScript or TypeScript modules, in order, bundled with
	// what they import into theme/theme.js.
	Scripts []string `json:"scripts,omitempty"`
}

// ThemeFont is one font face of a theme.
type ThemeFont struct {
	Family string `json:"family"`
	Src    string `json:"src"`
	Weight string `json:"weight,omitempty"`
	Style  string `json:"style,omitempty"`
}

// ThemeFile is the name of a theme package's manifest.
const ThemeFile = "heron-theme.json"

// Theme is a loaded theme package: its stylesheet, in the `theme` layer
// after the built-in theme, and the files the stylesheet and the top bar
// use, served under the assets prefix's theme/ folder.
type Theme struct {
	Spec    string
	Dir     string
	Name    string
	Version string
	CSS     []byte
	// JS is the bundled scripts, or nil.
	JS []byte
	// Logo is the logo's path under the assets prefix, or "", and
	// LogoLight its version for the light theme; Wordmark says the logo
	// holds the site's name.
	Logo      string
	LogoLight string
	Wordmark  bool
	// Icon and IconLight are the page icon's paths under the assets
	// prefix, or "".
	Icon      string
	IconLight string
	// Lockup and LockupLight are the home heading's logo, or "".
	Lockup      string
	LockupLight string
	Files       []Asset
}

// LoadTheme finds a theme package and reads it, with the themes it
// extends. spec is "npm:<name>@<major>", found in a node_modules folder at
// or above dir, or a folder relative to dir.
func LoadTheme(spec, dir string) (*Theme, error) {
	layers, err := themeLayers(spec, dir)
	if err != nil {
		return nil, err
	}
	leaf := layers[len(layers)-1]
	th := &Theme{Spec: spec, Dir: leaf.dir}
	var pj struct{ Name, Version string }
	if b, err := os.ReadFile(filepath.Join(leaf.dir, "package.json")); err == nil {
		_ = json.Unmarshal(b, &pj)
	}
	th.Name, th.Version = pj.Name, pj.Version
	var css strings.Builder
	name := th.Name
	if name == "" {
		name = spec
	}
	fmt.Fprintf(&css, "/* The theme %s %s, in the theme layer after the built-in theme. */\n@layer heron, theme;\n@layer theme {\n", name, th.Version)
	var cssEntries, jsEntries []string
	for _, l := range layers {
		for _, f := range l.m.Fonts {
			p, b, err := l.file(f.Src)
			if err != nil {
				return nil, err
			}
			th.Files = append(th.Files, Asset{Path: "theme/" + l.prefix + p, Content: b, Type: mimeOf(p)})
			w, st := f.Weight, f.Style
			if w == "" {
				w = "400"
			}
			if st == "" {
				st = "normal"
			}
			fmt.Fprintf(&css, "@font-face { font-family: %q; src: url(%q) format(%q); font-weight: %s; font-style: %s; font-display: swap; }\n", f.Family, l.prefix+p, fontFormat(p), w, st)
		}
		if l.m.Tokens != "" {
			_, b, err := l.file(l.m.Tokens)
			if err != nil {
				return nil, err
			}
			set, err := tokens.Parse(b)
			if err != nil {
				return nil, fmt.Errorf("theme %s: %s: %v", l.spec, l.m.Tokens, err)
			}
			css.WriteString(themeTokensCSS(set))
		}
		for _, list := range []struct {
			files []string
			into  *[]string
		}{{l.m.CSS, &cssEntries}, {l.m.Scripts, &jsEntries}} {
			for _, c := range list.files {
				p, _, err := l.file(c)
				if err != nil {
					return nil, err
				}
				*list.into = append(*list.into, filepath.Join(l.dir, p))
			}
		}
	}
	if len(cssEntries) > 0 {
		b, assets, err := bundleTheme(spec, leaf.dir, "theme.css", cssEntries, true)
		if err != nil {
			return nil, err
		}
		css.Write(b)
		th.Files = append(th.Files, assets...)
	}
	if len(jsEntries) > 0 {
		b, assets, err := bundleTheme(spec, leaf.dir, "theme.js", jsEntries, false)
		if err != nil {
			return nil, err
		}
		th.JS = b
		th.Files = append(th.Files, assets...)
		th.Files = append(th.Files, Asset{Path: "theme/theme.js", Content: b, Type: mimeOf("theme.js")})
	}
	css.WriteString("}\n")
	th.CSS = []byte(css.String())
	// Each image is the nearest theme's that sets it; a light logo goes
	// with the logo of the same theme.
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].m.Logo != "" {
			l := layers[i]
			p, b, err := l.file(l.m.Logo)
			if err != nil {
				return nil, err
			}
			th.Files = append(th.Files, Asset{Path: "theme/" + l.prefix + p, Content: b, Type: mimeOf(p)})
			th.Logo = "theme/" + l.prefix + p
			th.Wordmark = l.m.Wordmark
			if l.m.LogoLight != "" {
				p, b, err := l.file(l.m.LogoLight)
				if err != nil {
					return nil, err
				}
				th.Files = append(th.Files, Asset{Path: "theme/" + l.prefix + p, Content: b, Type: mimeOf(p)})
				th.LogoLight = "theme/" + l.prefix + p
			}
			break
		}
	}
	for _, ic := range []struct {
		src func(*ThemeManifest) string
		dst *string
	}{
		{func(m *ThemeManifest) string { return m.Icon }, &th.Icon},
		{func(m *ThemeManifest) string { return m.IconLight }, &th.IconLight},
		{func(m *ThemeManifest) string { return m.Lockup }, &th.Lockup},
		{func(m *ThemeManifest) string { return m.LockupLight }, &th.LockupLight},
	} {
		for i := len(layers) - 1; i >= 0; i-- {
			l := layers[i]
			src := ic.src(&l.m)
			if src == "" {
				continue
			}
			p, b, err := l.file(src)
			if err != nil {
				return nil, err
			}
			th.Files = append(th.Files, Asset{Path: "theme/" + l.prefix + p, Content: b, Type: mimeOf(p)})
			*ic.dst = "theme/" + l.prefix + p
			break
		}
	}
	th.Files = append([]Asset{{Path: "theme/theme.css", Content: th.CSS, Type: mimeOf("theme.css")}}, th.Files...)
	return th, nil
}

// themeLayer is one theme of a chain of themes that extend each other:
// its manifest, its folder, and the folder under theme/ its files are
// served from, "" for the site's own theme and "base/" more for each
// theme further down.
type themeLayer struct {
	spec, dir, prefix string
	m                 ThemeManifest
}

// themeLayers reads the theme spec names and the themes it extends, the
// furthest base first.
func themeLayers(spec, dir string) ([]*themeLayer, error) {
	var chain []*themeLayer
	seen := map[string]bool{}
	prefix := ""
	for spec != "" {
		pkgDir, err := findTheme(spec, dir)
		if err != nil {
			return nil, err
		}
		if abs, err := filepath.Abs(pkgDir); err == nil {
			pkgDir = abs
		}
		if seen[pkgDir] {
			return nil, fmt.Errorf("theme %s: extends itself", spec)
		}
		seen[pkgDir] = true
		raw, err := os.ReadFile(filepath.Join(pkgDir, ThemeFile))
		if err != nil {
			return nil, fmt.Errorf("theme %s: %s has no %s", spec, pkgDir, ThemeFile)
		}
		l := &themeLayer{spec: spec, dir: pkgDir, prefix: prefix}
		if err := json.Unmarshal(raw, &l.m); err != nil {
			return nil, fmt.Errorf("theme %s: %s: %v", spec, ThemeFile, err)
		}
		chain = append([]*themeLayer{l}, chain...)
		spec, dir, prefix = l.m.Extends, pkgDir, prefix+"base/"
	}
	return chain, nil
}

// file reads a file of the theme by its path relative to the theme's
// folder, which it must stay inside.
func (l *themeLayer) file(rel string) (string, []byte, error) {
	clean := filepath.ToSlash(filepath.Clean(rel))
	if filepath.IsAbs(rel) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", nil, fmt.Errorf("theme %s: %s is outside the package", l.spec, rel)
	}
	b, err := os.ReadFile(filepath.Join(l.dir, clean))
	if err != nil {
		return "", nil, fmt.Errorf("theme %s: %v", l.spec, err)
	}
	return clean, b, nil
}

// themeTokensCSS writes the tokens a theme sets: colours only where the
// theme gives a value for that theme, so a colour set for dark alone keeps
// the built-in light value.
func themeTokensCSS(s *tokens.Set) string {
	block := func(sel string, light, values bool) string {
		var lines []string
		for _, c := range s.Colors {
			v := c.Dark
			if light {
				v = c.Light
			}
			if c.Alias != "" {
				v = "var(" + tokens.Var("color", c.Alias) + ")"
			}
			if v != "" {
				lines = append(lines, "  "+tokens.Var("color", c.Name)+": "+v+";")
			}
		}
		if values {
			for _, v := range s.Values {
				lines = append(lines, "  "+tokens.Var(v.Group, v.Name)+": "+v.Value+";")
			}
		}
		if len(lines) == 0 {
			return ""
		}
		return sel + " {\n" + strings.Join(lines, "\n") + "\n}\n"
	}
	out := block(":root,\n[data-theme=\"dark\"]", false, true) + block(`[data-theme="light"]`, true, false)
	if l := block(`:root:not([data-theme="dark"])`, true, false); l != "" {
		out += "@media (prefers-color-scheme: light) {\n" + l + "}\n"
	}
	return out
}

func fontFormat(p string) string {
	switch filepath.Ext(p) {
	case ".woff2":
		return "woff2"
	case ".woff":
		return "woff"
	case ".otf":
		return "opentype"
	}
	return "truetype"
}

// findTheme returns a theme package's folder.
func findTheme(spec, dir string) (string, error) {
	if rest, ok := strings.CutPrefix(spec, "npm:"); ok {
		name, major := rest, ""
		if i := strings.LastIndex(rest, "@"); i > 0 {
			name, major = rest[:i], rest[i+1:]
		}
		for d := dir; ; d = filepath.Dir(d) {
			p := filepath.Join(d, "node_modules", filepath.FromSlash(name))
			if b, err := os.ReadFile(filepath.Join(p, "package.json")); err == nil {
				var pj struct{ Version string }
				_ = json.Unmarshal(b, &pj)
				if major != "" && strings.SplitN(pj.Version, ".", 2)[0] != major {
					return "", fmt.Errorf("theme %s: node_modules has %s@%s", spec, name, pj.Version)
				}
				return p, nil
			}
			if d == filepath.Dir(d) {
				break
			}
		}
		return "", fmt.Errorf("theme %s: %s isn't installed in node_modules above %s", spec, name, dir)
	}
	p := spec
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return "", fmt.Errorf("theme %s: no folder %s", spec, p)
	}
	return p, nil
}
