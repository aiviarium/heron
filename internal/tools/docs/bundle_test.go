package docs

import (
	"strings"
	"testing"
)

func TestThemeBundles(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"heron-theme.json": `{"css": ["main.css"], "scripts": ["src/main.ts", "extra.js"]}`,
		"main.css":         `@import "./parts/hero.css"; .a { color: red; }`,
		"parts/hero.css":   `.hero { background: url("../img/bg.png"); }`,
		"img/bg.png":       "png",
		"src/main.ts":      `import { greet } from "./greet"; const n: number = 2; greet(n);`,
		"src/greet.ts":     `export function greet(n: number): void { document.body.dataset.greeted = String(n); }`,
		"extra.js":         `window.extraLoaded = true;`,
	})
	th, err := LoadTheme(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	css := string(th.CSS)
	if !strings.Contains(css, ".hero") || !strings.Contains(css, "color:red") || !strings.Contains(css, "@layer theme {") {
		t.Errorf("css not bundled in the theme layer:\n%s", css)
	}
	js := string(th.JS)
	if strings.Contains(js, ": number") || !strings.Contains(js, "greeted") || !strings.Contains(js, "extraLoaded") {
		t.Errorf("scripts not bundled:\n%s", js)
	}
	if strings.Index(js, "greeted") > strings.Index(js, "extraLoaded") {
		t.Errorf("scripts out of order:\n%s", js)
	}
	paths := map[string]bool{}
	for _, f := range th.Files {
		paths[f.Path] = true
	}
	if !paths["theme/theme.js"] {
		t.Errorf("no theme/theme.js in %v", paths)
	}
	var img string
	for p := range paths {
		if strings.HasPrefix(p, "theme/bg-") && strings.HasSuffix(p, ".png") {
			img = strings.TrimPrefix(p, "theme/")
		}
	}
	if img == "" || !strings.Contains(css, img) {
		t.Errorf("image %q not copied or referenced: %v\n%s", img, paths, css)
	}
}

func TestThemeBundleErrors(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"heron-theme.json": `{"scripts": ["main.ts"]}`,
		"main.ts":          `import "./missing";`,
	})
	_, err := LoadTheme(dir, dir)
	if err == nil || !strings.Contains(err.Error(), "main.ts:1") || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("error = %v", err)
	}
}

func TestThemeScriptLinked(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"heron-theme.json": `{"scripts": ["main.js"]}`,
		"main.js":          `console.log(1)`,
	})
	th, err := LoadTheme(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	if th.JS == nil {
		t.Fatal("no script")
	}
}

func TestThemeExtends(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"base/heron-theme.json": `{"tokens": "tokens.json", "css": ["base.css"], "logo": "logo.svg", "icon": "icon.svg", "fonts": [{"family": "F", "src": "f.woff2"}]}`,
		"base/tokens.json":      `{"color": {"accent": {"dark": "#111111", "light": "#222222", "role": "mark"}}, "radius": {"card": "9px"}}`,
		"base/base.css":         `.base { background: url("./bg.png"); }`,
		"base/bg.png":           "png",
		"base/logo.svg":         "<svg/>",
		"base/icon.svg":         "<svg/>",
		"base/f.woff2":          "font",
		"site/heron-theme.json": `{"extends": "../base", "tokens": "tokens.json", "css": ["site.css"], "logo": "logo.svg"}`,
		"site/tokens.json":      `{"color": {"accent": {"dark": "#333333", "light": "#444444", "role": "mark"}}}`,
		"site/site.css":         `.site { color: red; }`,
		"site/logo.svg":         "<svg/>",
	})
	th, err := LoadTheme("./site", dir)
	if err != nil {
		t.Fatal(err)
	}
	css := string(th.CSS)
	for _, want := range []string{".base", ".site", "#111111", "#333333", "9px", `url("base/f.woff2")`} {
		if !strings.Contains(css, want) {
			t.Errorf("css lacks %s:\n%s", want, css)
		}
	}
	if strings.Index(css, "#111111") > strings.Index(css, "#333333") || strings.Index(css, ".base") > strings.Index(css, ".site") {
		t.Errorf("the base doesn't come first:\n%s", css)
	}
	if th.Logo != "theme/logo.svg" || th.Icon != "theme/base/icon.svg" {
		t.Errorf("logo %q, icon %q", th.Logo, th.Icon)
	}
	paths := map[string]bool{}
	for _, f := range th.Files {
		paths[f.Path] = true
	}
	for _, p := range []string{"theme/logo.svg", "theme/base/icon.svg", "theme/base/f.woff2"} {
		if !paths[p] {
			t.Errorf("no %s in %v", p, paths)
		}
	}
	loop := writeFiles(t, map[string]string{
		"a/heron-theme.json": `{"extends": "../b"}`,
		"b/heron-theme.json": `{"extends": "../a"}`,
	})
	if _, err := LoadTheme("./a", loop); err == nil || !strings.Contains(err.Error(), "extends itself") {
		t.Errorf("a loop: %v", err)
	}
}

func TestThemeExtendsFlair(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"site/heron-theme.json": `{"extends": "heron:flair", "tokens": "tokens.json", "css": ["site.css"]}`,
		"site/tokens.json":      `{"color": {"accent": {"dark": "#333333", "light": "#444444", "role": "mark"}}}`,
		"site/site.css":         `.site { color: red; }`,
	})
	th, err := LoadTheme("./site", dir)
	if err != nil {
		t.Fatal(err)
	}
	css := string(th.CSS)
	// Flair's tokens, its sheet, then the site's.
	for _, want := range []string{"--flair-tint", ".site", "#333333", "--h-radius-card"} {
		if !strings.Contains(css, want) {
			t.Errorf("css lacks %s:\n%s", want, css)
		}
	}
	if strings.Index(css, "--flair-tint") > strings.Index(css, ".site") {
		t.Errorf("Flair doesn't come first:\n%s", css)
	}
	if th, err := LoadTheme("heron:flair", dir); err != nil || !strings.Contains(string(th.CSS), "--flair-tint") {
		t.Errorf("heron:flair as the site's theme: %v", err)
	}
	if _, err := LoadTheme("heron:nope", dir); err == nil {
		t.Error("an unknown builtin theme loads")
	}
}
