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
