package docs

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

// bundleTheme bundles a theme's stylesheets or scripts, in order, into one
// file named out, with what they import (a relative entry is relative to
// dir) and the files they reference,
// which are returned beside it under their hashed names.
func bundleTheme(spec, dir, out string, entries []string, css bool) ([]byte, []Asset, error) {
	var stdin strings.Builder
	loader := api.LoaderJS
	for _, e := range entries {
		e = filepath.ToSlash(e)
		if !filepath.IsAbs(e) && !strings.HasPrefix(e, themeNamespace+":") {
			e = "./" + e
		}
		if css {
			fmt.Fprintf(&stdin, "@import %q;\n", e)
			loader = api.LoaderCSS
		} else {
			fmt.Fprintf(&stdin, "import %q;\n", e)
		}
	}
	files := map[string]api.Loader{}
	for _, x := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".ico", ".woff", ".woff2", ".ttf", ".otf"} {
		files[x] = api.LoaderFile
	}
	r := api.Build(api.BuildOptions{
		Stdin:             &api.StdinOptions{Contents: stdin.String(), ResolveDir: dir, Sourcefile: out, Loader: loader},
		Bundle:            true,
		Outfile:           filepath.Join(dir, out),
		AssetNames:        "[name]-[hash]",
		Loader:            files,
		Format:            api.FormatESModule,
		Target:            api.ES2020,
		MinifyWhitespace:  true,
		MinifySyntax:      true,
		MinifyIdentifiers: !css,
		LegalComments:     api.LegalCommentsEndOfFile,
		Write:             false,
		LogLevel:          api.LogLevelSilent,
		Plugins:           []api.Plugin{builtinThemePlugin},
	})
	if len(r.Errors) > 0 {
		m := r.Errors[0]
		if l := m.Location; l != nil {
			return nil, nil, fmt.Errorf("theme %s: %s:%d: %s", spec, l.File, l.Line, m.Text)
		}
		return nil, nil, fmt.Errorf("theme %s: %s", spec, m.Text)
	}
	var main []byte
	var assets []Asset
	for _, f := range r.OutputFiles {
		rel, err := filepath.Rel(dir, f.Path)
		if err != nil {
			return nil, nil, err
		}
		rel = filepath.ToSlash(rel)
		if rel == out {
			main = f.Contents
			continue
		}
		assets = append(assets, Asset{Path: "theme/" + rel, Content: f.Contents, Type: mimeOf(rel)})
	}
	return main, assets, nil
}

// themeNamespace is the bundler's namespace for the files of the themes
// Heron ships, as "heron-theme:flair/flair.css".
const themeNamespace = "heron-theme"

// builtinThemePlugin reads the files of the themes Heron ships, and the
// files they import, from builtinThemes.
var builtinThemePlugin = api.Plugin{Name: "heron-theme", Setup: func(b api.PluginBuild) {
	b.OnResolve(api.OnResolveOptions{Filter: "^" + themeNamespace + ":"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
		return api.OnResolveResult{Path: strings.TrimPrefix(a.Path, themeNamespace+":"), Namespace: themeNamespace}, nil
	})
	b.OnResolve(api.OnResolveOptions{Filter: ".*", Namespace: themeNamespace}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
		return api.OnResolveResult{Path: path.Join(path.Dir(a.Importer), a.Path), Namespace: themeNamespace}, nil
	})
	b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: themeNamespace}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
		name, rel, _ := strings.Cut(a.Path, "/")
		fsys := builtinThemes[name]
		if fsys == nil {
			return api.OnLoadResult{}, fmt.Errorf("no theme %s", name)
		}
		b, err := fs.ReadFile(fsys, rel)
		if err != nil {
			return api.OnLoadResult{}, err
		}
		text := string(b)
		loader := api.LoaderCSS
		if !strings.HasSuffix(rel, ".css") {
			loader = api.LoaderJS
		}
		return api.OnLoadResult{Contents: &text, Loader: loader}, nil
	})
}}
