package docs

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/lint"
	"github.com/aiviarium/heron/internal/core/registry"
	"github.com/aiviarium/heron/internal/core/resolve"
)

const suiteEntry = "../../../examples/suite/index.heron"

var (
	tabsRe    = regexp.MustCompile(`(?s)<nav class="tabs".*?</nav>`)
	sidebarRe = regexp.MustCompile(`(?s)<nav class="sidebar".*?</nav>`)
	switchRe  = regexp.MustCompile(`(?s)<details class="area-switch">.*?</details>`)
	treeRe    = regexp.MustCompile(`(?s)<div class="sidebar-in">.*?</nav>`)
	narrowRe  = regexp.MustCompile(`(?s)<div class="nav-areas">.*?</div>`)
)

// navTree is a page's navigation tree, without the tabs it shows on narrow
// screens.
func navTree(h string) string { return narrowRe.ReplaceAllString(treeRe.FindString(h), "") }

// The docs block's areas: a `<menu>` area is an entry of the switcher at
// the top of the sidebar, and the switcher's areas share one tab, titled
// as the one the page is in; a `<tab>` area, the default, is a tab of its
// own. The home page is the first area's, and each area's navigation
// holds its node's page first and the pages below it.
func TestSiteAreas(t *testing.T) {
	_, f := lensFiles(t, suiteEntry)
	notes := f["notes.syncing.html"]
	mustHave(t, "notes tabs", tabsRe.FindString(notes), `<a href="notes.html" aria-current="true">Notes</a>`, `<a href="help.html">Help</a>`)
	mustNotHave(t, "notes tabs", tabsRe.FindString(notes), ">Calendar<", ">Docs<", ">Glossary<")
	sw := switchRe.FindString(notes)
	mustHave(t, "notes switcher", sw, `<span class="t">Notes</span>`,
		`<a href="notes.html" aria-current="true"><span class="area-switch-title">`, `Notes</span><span class="area-switch-text">Notes keeps a folder of notes in sync across devices.</span>`,
		`<a href="calendar.html"><span class="area-switch-title">`)
	if strings.Index(sw, `href="notes.html"`) > strings.Index(sw, `href="calendar.html"`) {
		t.Error("the switcher doesn't keep the docs block's order")
	}
	nav := navTree(notes)
	mustHave(t, "notes nav", nav, `href="notes.html"`, `href="notes.start.html"`, `href="notes.syncing.html" aria-current="page"`)
	mustNotHave(t, "notes nav", nav, `href="calendar.`, `href="help.`)
	if strings.Contains(nav, `class="area-switch"`) || !strings.Contains(sidebarRe.FindString(notes), `<nav class="sidebar" aria-label="Navigation"><details class="area-switch">`) {
		t.Error("the switcher isn't at the top of the sidebar, before the navigation's tree")
	}
	// The switcher's tab is titled as the area the page is in.
	cal := f["calendar.events.html"]
	mustHave(t, "calendar tabs", tabsRe.FindString(cal), `<a href="calendar.html" aria-current="true">Calendar</a>`)
	mustHave(t, "calendar switcher", switchRe.FindString(cal), `<span class="t">Calendar</span>`)
	// A tab area has no switcher.
	help := f["help.accounts.html"]
	mustHave(t, "help tabs", tabsRe.FindString(help), `<a href="notes.html">Notes</a>`, `<a href="help.html" aria-current="true">Help</a>`)
	mustNotHave(t, "help", help, `class="area-switch"`)
	// The home page is the first area's.
	mustHave(t, "home tabs", tabsRe.FindString(f["index.html"]), `<a href="notes.html" aria-current="true">Notes</a>`)
	// The site's pages close every area's navigation.
	for _, p := range []string{"notes.html", "help.html", "contributor/calendar.html"} {
		mustHave(t, p+" site pages", sidebarRe.FindString(f[p]), `<div class="nav-group nav-site">`, `href="_glossary.html"`)
	}
}

// apiScopeTree has a folder that describes one API, its errors in a
// section of their own, beside a section a reader reads through.
const apiScopeTree = `import("std/doc@1", "std/types@1", "std/site@1")

include("./store_api/")

guide: section {
  | How to use the store.

  @icon("compass")
  basics: section {
    | The basics, with an icon its author chose.
  }

  more: section {
    | More, with none.
  }
}

site {
  lenses = [user, contributor, explore]
}
`

const apiScopeFolder = `| The store's API.

store: api {
  get(id: String): op(String) {{ Returns an item. }}
}

errors: section {
  gone: error(404) {
    title = "no item {id}"
    id: String
  }
}
`

// A folder that holds an api and no page but its errors' is listed in
// the Reference alone; the navigation's top level shows an icon an entry's
// node sets, and a site page's own, and never a kind's; a top-level entry
// with none shows a neutral one; a sub-item shows no icon, nor an icon's
// space, even one its node sets; and the gathered pages are never listed
// twice.
func TestAPIScopesAndNavIcons(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(apiScopeTree), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "store_api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "store_api", "index.heron"), []byte(apiScopeFolder), 0o644); err != nil {
		t.Fatal(err)
	}
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	for _, p := range []string{"contributor/guide.html", "explore/guide.html"} {
		nav := navTree(f[p])
		mustNotHave(t, p+" nav", nav, `href="store_api.html"`, `href="store_api.errors.html"`)
		if !regexp.MustCompile(`<a href="guide.basics.html"[^>]*><span class="t">`).MatchString(nav) {
			t.Errorf("%s: an entry below the top level shows the icon its node sets:\n%s", p, nav)
		}
		if !regexp.MustCompile(`<a href="guide.more.html"[^>]*><span class="t">`).MatchString(nav) {
			t.Errorf("%s: an entry below the top level keeps an icon's space:\n%s", p, nav)
		}
		// files: its first path is the folded corner of the front page.
		if !regexp.MustCompile(`<a href="guide.html"[^>]*><svg class="icon"[^>]*><path d="M20 7h-3a2 2 0 0 1-2-2V2" />`).MatchString(nav) {
			t.Errorf("%s: a top-level branch without an icon of its own doesn't show files:\n%s", p, nav)
		}
		if !regexp.MustCompile(`<a href="_diagnostics.html"[^>]*><svg class="icon"`).MatchString(nav) {
			t.Errorf("%s: the Errors page shows no icon:\n%s", p, nav)
		}
		if n := strings.Count(nav, `href="_glossary.html"`) + strings.Count(nav, `href="_diagnostics.html"`); n > 1 {
			t.Errorf("%s: a gathered page is listed twice", p)
		}
	}
	scope := f["explore/store_api.html"]
	if strings.Contains(tabsRe.FindString(scope), `>Reference</a>`) {
		t.Error("api scope: the Reference is a tab of the top bar")
	}
	if !refLinkRe.MatchString(sidebarRe.FindString(scope)) {
		t.Error("api scope: the sidebar's site group doesn't link the Reference as current")
	}
	mustHave(t, "reference nav", sidebarRe.FindString(scope), `href="store_api.store.html"`)
}

// gapsTree has an intent gap, a goal nothing serves, and a feature with
// two rules about a part, one an error carries out.
const gapsTree = `import("std/doc@1", "std/types@1", "std/lint@1", "std/site@1")

writer: actor {{ Someone who keeps notes. }}

syncer: part {{ Copies notes to the store. }}

kept: goal {{ A note is never lost. }}

lonely: goal {{ Nobody serves this. }}

sync: feature(kept, writer) {
  | How a sync copies notes.

  copies: rule(syncer) {
    must {{ copy every changed note }}
  }

  reports: rule(syncer) {
    must {{ report a note it can't read }}
  }

  unreadable: error(422, id = "unreadable") {
    title = "can't read {file}"
    file: String
    | Reported as [sync.reports] says.
  }
}

notes: feature(kept, writer) {
  | Where notes are kept.

  listed: rule(writer) {
    may {{ list every note }}
  }
}

site {
  lenses = [user, contributor, explore]
}
`

// The gaps page gathers the intent gaps heron lint reports, by feature,
// at the bottom of every area's navigation, in the lenses that show the
// parts; contract coverage is a figure on a feature's page and a column
// of the Features page there, "—" for a feature with no rule about a part
// or the system; the user lens has neither, and a tree with no intent gap
// has no gaps page. A feature's goals and its count of requirements are on
// its line of the Features page, and its facts on its page, in every lens,
// never in a hover card.
func TestGapsAndContractCoverage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.heron"), []byte(gapsTree), 0o644); err != nil {
		t.Fatal(err)
	}
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	for _, l := range []string{"contributor/", "explore/"} {
		gaps := f[l+"_gaps.html"]
		mustHave(t, l+"gaps", gaps, `<details class="gap-group"><summary><code>lonely</code> <span class="gap-count">1</span>`, `href="index.html#lonely"`, `nothing serves lonely`)
		mustNotHave(t, l+"gaps", gaps, "copies")
		mustHave(t, l+"nav", sidebarRe.FindString(f[l+"sync.html"]), `<div class="nav-group nav-site">`, `href="_gaps.html"`)
		mustHave(t, l+"feature", f[l+"sync.html"], `<p class="feature-contract"><span class="feature-contract-label">Contract coverage</span> <span class="feature-figure">1 of 2</span>`)
		mustHave(t, l+"features", f[l+"_features.html"], `<p class="features-head"><span>Feature</span><span>Contract coverage</span></p>`, `<span class="feature-figure">1 of 2</span>`, `<span class="feature-figure">—</span>`)
		mustHave(t, l+"feature without", f[l+"notes.html"], `<span class="feature-contract-label">Contract coverage</span> <span class="feature-figure">—</span>`)
	}
	for _, l := range []string{"", "contributor/", "explore/"} {
		mustHave(t, l+"features facts", f[l+"_features.html"], `<span class="feature-meta">Goal <a`, `Requirements 2</span>`)
		mustHave(t, l+"feature facts", f[l+"sync.html"], `<p class="feature-meta">Goal <a`)
		mustNotHave(t, l+"features facts", f[l+"_features.html"], `rule-meta`)
	}
	if _, ok := f["_gaps.html"]; ok {
		t.Error("the user lens has a gaps page")
	}
	mustNotHave(t, "user nav", sidebarRe.FindString(f["sync.html"]), `href="_gaps.html"`)
	mustNotHave(t, "user feature", f["sync.html"], "feature-contract", "Contract coverage")
	mustNotHave(t, "user features", f["_features.html"], "feature-figure", "Contract coverage")
	// Without an intent gap there's no gaps page.
	_, k := lensFiles(t, kite)
	for p := range k {
		if strings.HasSuffix(p, "_gaps.html") {
			t.Errorf("%s: a gaps page with no gap in it", p)
		}
	}
}

// groupTree groups areas under entries of the top bar: Learn a tab of its
// own, Docs a group of one area, Specification a group of two, one of
// them an area of two nodes with its own title, icon and description.
const groupTree = `import("std/doc@1", "std/site@1")

@icon("graduation-cap")
learn: section {
  | Start here.
}

guide: section {
  | How to use it.
}

@icon("braces")
language: section {
  | The language, part by part.
}

core: section {
  | The core protocol.

  framing: section {
    | Frames.
  }
}

wire: section {
  | The wire format.
}

site {
  area(learn)
  group("Docs") {
    area(guide)
  }
  group("Specification") {
    area(language)
    area(core, wire) {
      title = "Core protocol"
      icon = "layers"
      description = "Sessions, calls and the wire, under every profile."
    }
  }
}
`

// A group is one entry of the top bar, at the place of its first area,
// opening to its areas with their icon and description, else their first
// sentence, current where the page is in one of them; a group the lens
// keeps one area of is a tab titled as the group; an area of several nodes lists each node's page
// with the pages below it, titled and marked as the area says.
func TestSiteGroups(t *testing.T) {
	dir := writeFiles(t, map[string]string{"index.heron": groupTree})
	_, f := lensFiles(t, filepath.Join(dir, "index.heron"))
	core := f["core.framing.html"]
	tabs := tabsRe.FindString(core)
	mustHave(t, "tabs", tabs,
		`<a href="learn.html">Learn</a>`,
		`<a href="guide.html">Docs</a>`,
		`<details class="tab-menu" data-current><summary>Specification</summary><ul>`,
		`<a href="language.html"><span class="tab-menu-title">`, `Language</span><span class="tab-menu-text">The language, part by part.</span>`,
		`<a href="core.html" aria-current="true"><span class="tab-menu-title">`, `Core protocol</span><span class="tab-menu-text">Sessions, calls and the wire, under every profile.</span>`)
	if i, j, k := strings.Index(tabs, ">Learn<"), strings.Index(tabs, ">Docs<"), strings.Index(tabs, ">Specification<"); i > j || j > k {
		t.Errorf("the top bar doesn't keep the site block's order:\n%s", tabs)
	}
	if !strings.Contains(tabs, `<path d="m12.83 2.18`) {
		t.Errorf("the area of several nodes doesn't show the icon it names:\n%s", tabs)
	}
	nav := navTree(core)
	mustHave(t, "core nav", nav, `href="core.html"`, `href="core.framing.html" aria-current="page"`, `href="wire.html"`)
	mustNotHave(t, "core nav", nav, `href="language.html"`, `href="learn.html"`)
	if !strings.Contains(nav, `<details class="nav-branch" data-key="core.html" open><summary><a href="core.html"`) {
		t.Errorf("an area of several nodes doesn't keep each node's page as a branch:\n%s", nav)
	}
	mustHave(t, "narrow", narrowRe.FindString(core), `<a href="language.html">Language</a>`, `<a href="core.html" aria-current="true">Core protocol</a>`, `<a href="guide.html">Docs</a>`)
	lang := tabsRe.FindString(f["language.html"])
	mustHave(t, "language tabs", lang, `<a href="language.html" aria-current="true"><span class="tab-menu-title">`)
	mustNotHave(t, "learn tabs", tabsRe.FindString(f["learn.html"]), `data-current`)
}

// A site declaring areas warns when a top-level section with a page is
// left in the catch-all Docs area, and doesn't warn when every section
// is claimed or when no areas are declared.
func TestSiteUnclaimedSections(t *testing.T) {
	checkWarnings := func(t *testing.T, files map[string]string) (diag.List, diag.List) {
		t.Helper()
		dir := writeFiles(t, files)
		id, err := resolve.Canonical(filepath.Join(dir, "index.heron"))
		if err != nil {
			t.Fatal(err)
		}
		res := check.NewSession().Check(id)
		if res.Diags.HasErrors() {
			t.Fatalf("check: %v", res.Diags)
		}
		r := registry.New()
		Register(r)
		ls := NewLenses(res.Tree, res.Checker, Options{Registry: r})
		return ls.Warnings(), lint.Run(r, res)
	}

	t.Run("unclaimed section warns", func(t *testing.T) {
		unclaimed := strings.Replace(groupTree, "  group(\"Docs\") {\n    area(guide)\n  }\n", "", 1)
		ws, lds := checkWarnings(t, map[string]string{"index.heron": unclaimed})
		if len(ws) != 1 {
			t.Fatalf("want 1 site warning, got %d: %+v", len(ws), ws)
		}
		if ws[0].Severity != diag.Warning || ws[0].Code != siteAreaLint || !strings.Contains(ws[0].Message, "section guide is in no area") || !strings.Contains(ws[0].Message, "area(...)") || !strings.Contains(ws[0].Message, "group(...)") {
			t.Errorf("unexpected site warning: %+v", ws[0])
		}
		if len(lds) != 1 || lds[0].Severity != diag.Warning || lds[0].Code != siteAreaLint || lds[0].Message != ws[0].Message || !strings.HasSuffix(lds[0].File, "index.heron") {
			t.Errorf("unexpected lint diagnostics: %+v", lds)
		}

		// Also verify buildSite prints the warning to stderr without failing.
		dir := writeFiles(t, map[string]string{"index.heron": unclaimed})
		id, _ := resolve.Canonical(filepath.Join(dir, "index.heron"))
		res := check.NewSession().Check(id)
		r := registry.New()
		Register(r)
		origStderr := os.Stderr
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stderr = pw
		_, _, buildErr := buildSite(context.Background(), r, res.Tree, res.Checker, dir, filepath.Join(dir, OutDir), "", 0)
		pw.Close()
		os.Stderr = origStderr
		buf := make([]byte, 4096)
		n, _ := pr.Read(buf)
		pr.Close()
		if buildErr != nil {
			t.Fatalf("buildSite failed: %v", buildErr)
		}
		if !strings.Contains(string(buf[:n]), "heron generate: section guide is in no area") {
			t.Errorf("buildSite stderr lacks warning: %q", string(buf[:n]))
		}
	})

	t.Run("unclaimed subject section hidden in default lens warns once", func(t *testing.T) {
		spec := `import("std/schema@1", "std/doc@1", "std/site@1")

acme: package(version = "1.0.0", sealed = true) {
  | Acme spec.

  alice: actor {{ Someone. }}

  core: section {
    | Core.
  }

  guide: section {
    | Authoring rules.
    r: rule(alice) {
      must {{ write clearly }}
    }
  }
}
`
		docsIdx := `import("std/schema@1", "std/doc@1", "std/site@1", "../spec/")

acme_docs: package(version = "1.0.0") {
  learn: section {
    | Start here.
  }
}

site {
  subject = acme
  lenses = [user, contributor, explore]
  area(acme_docs.learn)
  area(acme.core)
}
`
		dir := t.TempDir()
		for p, src := range map[string]string{"spec/index.heron": spec, "docs/index.heron": docsIdx} {
			fp := filepath.Join(dir, p)
			if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fp, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		id, err := resolve.Canonical(filepath.Join(dir, "docs/index.heron"))
		if err != nil {
			t.Fatal(err)
		}
		res := check.NewSession().Check(id)
		if res.Diags.HasErrors() {
			t.Fatalf("check: %v", res.Diags)
		}
		r := registry.New()
		Register(r)
		ls := NewLenses(res.Tree, res.Checker, Options{Registry: r})
		ws := ls.Warnings()
		if len(ws) != 1 || !strings.Contains(ws[0].Message, "section acme.guide is in no area") {
			t.Fatalf("want 1 warning for acme.guide, got %+v", ws)
		}
		lds := lint.Run(r, res)
		if len(lds) != 1 || lds[0].Code != siteAreaLint || lds[0].Message != ws[0].Message {
			t.Fatalf("want 1 lint for acme.guide, got %+v", lds)
		}
	})

	t.Run("all sections claimed does not warn", func(t *testing.T) {
		ws, lds := checkWarnings(t, map[string]string{"index.heron": groupTree})
		if len(ws) != 0 {
			t.Errorf("want no site warnings, got %+v", ws)
		}
		if len(lds) != 0 {
			t.Errorf("want no lint diagnostics, got %+v", lds)
		}
	})

	t.Run("no areas declared does not warn", func(t *testing.T) {
		noAreas := strings.Split(groupTree, "\nsite {")[0] + "\nsite {}\n"
		ws, lds := checkWarnings(t, map[string]string{"index.heron": noAreas})
		if len(ws) != 0 {
			t.Errorf("want no site warnings, got %+v", ws)
		}
		if len(lds) != 0 {
			t.Errorf("want no lint diagnostics, got %+v", lds)
		}
	})
}
