package lint

import "testing"

// A macro whose template inserts only whole arguments is a fragment in
// all but name; one that builds a name from an argument stays a macro.
func TestMacroAsFragment(t *testing.T) {
	got := lintFiles(t, map[string]string{"index.heron": `import("std/schema@1", "std/types@2", "std/doc@1")

builds(name: String): macro = (heron)"""
  list_${name}s(): call
"""

static(who: Ref(actor), path: String): macro = (heron)"""
  greets: rule($who) {
    must {{ greet }}
  }

  @http<get>("$path")
  ping(): call
"""
`})
	wantOnly(t, got, "macro-as-fragment: macro static inserts only whole arguments")
}

// The members a fragment adds aren't linted where it's invoked, since the
// fragment's declaration is: a finding there would repeat at every
// invocation.
func TestLintsSkipInvokedMembers(t *testing.T) {
	got := lintFiles(t, map[string]string{"index.heron": `import("std/schema@1", "std/types@2", "std/doc@1")

kit: package(version = "1.0") {
  lets: fragment(on = [section]) {
    inner: section {
      let unused = 1
      | Text.
    }
  }
}

a: section {
  kit.lets()
}

b: section {
  kit.lets()
}
`})
	wantOnly(t, got, "unused-let: let unused is never used")
}
