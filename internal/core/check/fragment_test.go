package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/resolve"
)

const kitPkg = `import("std/schema@1", "std/types@2", "std/doc@1")

kit: package(version = "1.0") {
  /// The ops every service shares.
  probes: fragment(on = [types.service]) {
    /// Answers while the process runs.
    health(): call

    /// Answers once the service can take traffic.
    ready(): call(Readiness)
  }

  /// Their reference, for any service that has them.
  probe_notes: fragment(on = [section, package]) {
    expects(api: probes)

    | The service answers [api.health] and [api.ready].
  }

  Readiness: type {
    waiting_for: List(String)
  }

  greeting(who: Ref(actor)): fragment(on = [section], source = "./greeting.fragment.heron")
}
`

const greetingFragment = `greets: rule(who) {
  must {{ greet the reader }}
}

| Text the kit adds, for [who].
`

func kitFiles(index string) map[string]string {
	return map[string]string{
		"kit/index.heron":             kitPkg,
		"kit/greeting.fragment.heron": greetingFragment,
		"index.heron":                 index,
	}
}

func checkEntry(t *testing.T, files map[string]string, entry string) *Result {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := resolve.Canonical(filepath.Join(dir, entry))
	return NewSession().Check(id)
}

func messages(ds diag.List) string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Message)
	}
	return strings.Join(out, "\n")
}

// A fragment's members land in the body that invokes it, at the
// invocation's place, with its parameters bound to the arguments: the
// rule's subject is the actor the invocation passes, and references to
// what it added resolve.
func TestFragmentExpansion(t *testing.T) {
	r := checkSrc(t, kitFiles(`import("std/types@2", "std/doc@1", "./kit/")

writer: actor {{ Writes. }}

notes: service {
  get_note(id: String): call(String)
  kit.probes()
  delete_note(id: String): call
}

guide: section {
  kit.greeting(who = writer)
}

api: service {
  kit.probes()
}

kit.probe_notes()

page: section {{ [notes.health], [notes.ready], [guide.greets] and [api.ready]. }}
`))
	if len(r.Diags) != 0 {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
	var names []string
	for _, c := range r.Tree.Find("notes").Children {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, " "); got != "get_note health ready delete_note" {
		t.Fatalf("notes holds %q", got)
	}
	greets := r.Tree.Find("guide.greets")
	if greets == nil || greets.Use == nil || greets.Use.Fragment.Name != "greeting" {
		t.Fatalf("guide.greets isn't the greeting fragment's: %+v", greets)
	}
	r.Complete()
	found := false
	for p, n := range r.Checker.Refs {
		if n == r.Tree.Find("writer") && p.Text() == "who" {
			found = true
		}
	}
	if !found {
		t.Fatal("the rule's subject doesn't resolve to the actor the invocation passes")
	}
	if ret := r.Tree.Find("notes.ready"); ret == nil {
		t.Fatal("notes.ready is missing")
	}
}

// What depends on the invocation is reported there, with the fragment's
// line: a body its on doesn't list, a member that collides, an argument of
// the wrong kind or a missing one, and an expected member that's missing.
func TestFragmentInvocationProblems(t *testing.T) {
	r := checkSrc(t, kitFiles(`import("std/types@2", "std/doc@1", "./kit/")

writer: actor {{ Writes. }}

notes: service {
  kit.probes()
  health(): call
}

guide: section {
  kit.greeting(who = notes)
  kit.probes()
}

g2: section {
  kit.greeting()
}

store: service {
  get(id: String): call
}

api: section {
  kit.probe_notes()
}
`))
	got := messages(r.Diags)
	for _, want := range []string{
		"notes.health is declared twice",
		"fragment probes is invoked in a section body, and its on lists service",
		"fragment greeting takes an actor for who, and notes is a service",
		"fragment greeting needs the argument who",
		"api has no api, which it expects",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, d := range r.Diags {
		if strings.HasSuffix(d.File, ".fragment.heron") || strings.HasSuffix(d.File, "kit/index.heron") {
			t.Errorf("reported in the fragment's files, not at the invocation: %v", d)
		}
		if d.Code == "conflict" || d.Code == "invocation" {
			if len(d.Related) == 0 || !strings.HasSuffix(d.Related[0].File, "kit/index.heron") {
				t.Errorf("no related information on the fragment's line: %v", d)
			}
		}
	}
}

// A problem in a fragment's body is the declaration's: it's reported once,
// where the fragment is declared, and never again at an invocation.
func TestFragmentDeclarationProblemsStayThere(t *testing.T) {
	files := kitFiles(`import("std/types@2", "std/doc@1", "./kit/")

writer: actor {{ Writes. }}

guide: section {
  kit.greeting(who = writer)
}

guide2: section {
  kit.greeting(who = writer)
}
`)
	files["kit/greeting.fragment.heron"] = strings.Replace(greetingFragment, "rule(who)", "rulez(who)", 1)
	r := checkSrc(t, files)
	if len(r.Diags) != 0 {
		t.Fatalf("reported at an invocation:\n%s", messages(r.Diags))
	}
	r = checkEntry(t, files, "kit/index.heron")
	n := 0
	for _, d := range r.Diags {
		if strings.Contains(d.Message, "rulez") {
			n++
			if !strings.HasSuffix(d.File, "greeting.fragment.heron") {
				t.Errorf("reported away from the declaration: %v", d)
			}
		}
	}
	if n != 1 {
		t.Fatalf("the unknown kind is reported %d times:\n%s", n, messages(r.Diags))
	}
}

// The declaration's own rules: declared in a package body only, no
// parameter shadows a name in scope, and the body is tree, with no
// inserts, no code and no directives.
func TestFragmentDeclarationRules(t *testing.T) {
	r := checkSrc(t, map[string]string{"index.heron": `import("std/schema@1", "std/types@2", "std/doc@1")

loose: fragment(on = [section]) {
  | Loose.
}

Note: type {
  text: String
}

kit: package(version = "1.0") {
  shadowing(Note: String): fragment(on = [section]) {
    | Text.
  }

  inserting(name: String): fragment(on = [section]) {
    | Hello ${name}.
  }

  importing: fragment(on = [section]) {
    import("std/http@1")
  }

  nowhere: fragment(on = [section])
}
`})
	got := messages(r.Diags)
	for _, want := range []string{
		"fragment loose is declared outside a package",
		"the parameter Note of fragment shadowing shadows the name Note",
		"a fragment has no ${…}",
		"import stands only in a file body, and the body of fragment importing isn't one",
		"fragment nowhere takes a body or a source",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// An expects entry that names a fragment holds structurally: the node has
// each member the fragment declares, however it got there.
func TestExpectsNamesFragment(t *testing.T) {
	r := checkSrc(t, kitFiles(`import("std/types@2", "std/doc@1", "./kit/")

notes: service {
  health(): call
  ready(): call(kit.Readiness)
}

api: section {
  kit.probe_notes()
}
`))
	// The section is named api, but it's the section the fragment lands
	// in that it expects to have an api: a section has none.
	if !strings.Contains(messages(r.Diags), "api has no api") {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
	r = checkSrc(t, map[string]string{
		"kit/index.heron":             kitPkg,
		"kit/greeting.fragment.heron": greetingFragment,
		"index.heron": `import("std/schema@1", "std/types@2", "std/doc@1", "./kit/")

local: package(version = "1.0") {
  has_probes: fragment(on = [section]) {
    expects(svc: kit.probes)
    | Probed.
  }
}

svc: section {
  health(): call
  ready(): call(kit.Readiness)
}

outer: section {
  svc: section {
    health(): call
  }
  local.has_probes()
}
`})
	if !strings.Contains(messages(r.Diags), "outer.svc has no ready, which fragment probes declares") {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
}

// A macro's on is checked before it expands: invoked in a body it doesn't
// list, it isn't expanded, and the invocation is reported.
func TestMacroOn(t *testing.T) {
	r := checkSrc(t, map[string]string{"index.heron": `import("std/types@2", "std/doc@1")

ops(name: String): macro(on = [types.service]) = (heron)"""
  list_${name}s(): call
"""

store: service {
  ops(name = "pet")
}

guide: section {
  ops(name = "pet")
}
`})
	got := messages(r.Diags)
	if !strings.Contains(got, "macro ops is invoked in a section body, and its on lists service") || len(r.Diags) != 1 {
		t.Fatalf("diagnostics:\n%s", got)
	}
	if r.Tree.Find("store.list_pets") == nil || r.Tree.Find("guide.list_pets") != nil {
		t.Fatal("the macro expanded where it shouldn't, or didn't where it should")
	}
}

// Fragments invoking fragments are bounded, and a fragment may invoke a
// macro, whose output is checked where it lands.
func TestFragmentDepthAndMacros(t *testing.T) {
	r := checkSrc(t, map[string]string{"index.heron": `import("std/schema@1", "std/types@2", "std/doc@1")

ops(name: String): macro = (heron)"""
  list_${name}s(): call
"""

kit: package(version = "1.0") {
  again: fragment(on = [section]) {
    inner: section {
      again()
    }
  }

  pets: fragment(on = [types.service]) {
    ops(name = "pet")
  }
}

guide: section {
  kit.again()
}

store: service {
  kit.pets()
}
`})
	if !strings.Contains(messages(r.Diags), "more than 32 deep") {
		t.Fatalf("diagnostics: %v", r.Diags)
	}
	if r.Tree.Find("store.list_pets") == nil {
		t.Fatal("the macro the fragment invokes didn't expand")
	}
}
