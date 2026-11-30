package cli

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/aiviarium/heron/internal/core/check"
	"github.com/aiviarium/heron/internal/core/diag"
	"github.com/aiviarium/heron/internal/core/lint"
	"github.com/aiviarium/heron/internal/core/registry"
)

// autoFix is the first fix of a diagnostic that isn't a suggestion, or nil.
func autoFix(d diag.Diagnostic) *diag.Fix {
	for i := range d.Fixes {
		if !d.Fixes[i].Suggestion {
			return &d.Fixes[i]
		}
	}
	return nil
}

// applyFixes applies the first fix of each diagnostic that has one and isn't
// a suggestion, skipping a fix that overlaps one already taken, and returns
// the diagnostics left.
func applyFixes(ds diag.List) (diag.List, int, error) {
	byFile := map[string][]diag.Edit{}
	var rest diag.List
	n := 0
	for _, d := range ds {
		fx := autoFix(d)
		if fx == nil {
			rest = append(rest, d)
			continue
		}
		ok := true
		for _, e := range fx.Edits {
			for _, x := range byFile[e.File] {
				if e.Start < x.End && x.Start < e.End || e.Start == x.Start {
					ok = false
				}
			}
		}
		if !ok {
			rest = append(rest, d)
			continue
		}
		for _, e := range fx.Edits {
			byFile[e.File] = append(byFile[e.File], e)
		}
		n++
	}
	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, 0, err
		}
		src := string(b)
		edits := byFile[f]
		sort.Slice(edits, func(i, j int) bool { return edits[i].Start > edits[j].Start })
		for _, e := range edits {
			if e.Start < 0 || e.End > len(src) || e.Start > e.End {
				return nil, 0, fmt.Errorf("%s: a fix is out of range", f)
			}
			src = src[:e.Start] + e.New + src[e.End:]
		}
		st, err := os.Stat(f)
		if err != nil {
			return nil, 0, err
		}
		if err := os.WriteFile(f, []byte(src), st.Mode().Perm()); err != nil {
			return nil, 0, err
		}
	}
	return rest, n, nil
}

func fixCommand(r *registry.Registry) registry.Command {
	return registry.Command{
		Name:    "fix",
		Summary: "Applies the fixes of the checker's and the lints' findings that aren't suggestions",
		Usage:   "[entry points…]",
		Run:     func(env *registry.Env, args []string) int { return runFix(env, args, r) },
	}
}

// fixRounds bounds how often fix checks again after applying fixes, for the
// fixes a first round skipped because they overlapped one it took.
const fixRounds = 8

// runFix checks each tree, applies the first fix of every finding that has
// one and isn't a suggestion, in the tree's own files only, and checks
// again until nothing more applies. It prints how many it applied and the
// findings left that have a fix it couldn't apply.
func runFix(env *registry.Env, args []string, r *registry.Registry) int {
	fs := flag.NewFlagSet("fix", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ids, err := entries(env, fs.Args())
	if err != nil {
		fmt.Fprintln(env.Stderr, "heron fix:", err)
		return 2
	}
	total := 0
	var left diag.List
	var s *check.Session
	for round := 0; round < fixRounds; round++ {
		s = check.NewSession()
		var fixable diag.List
		for _, id := range ids {
			res := s.Check(id)
			own := map[string]bool{}
			for _, f := range res.Tree.Files {
				if !f.ID.IsStd() && f.Expansion == nil {
					own[string(f.ID)] = true
				}
			}
			for _, d := range append(append(diag.List(nil), res.Diags...), lint.Run(r, res)...) {
				if fx := autoFix(d); fx != nil && editsIn(fx, own) {
					fixable = append(fixable, d)
				}
			}
		}
		if len(fixable) == 0 {
			left = nil
			break
		}
		rest, n, err := applyFixes(fixable.Sort())
		if err != nil {
			fmt.Fprintln(env.Stderr, "heron fix:", err)
			return 1
		}
		total += n
		left = rest
		if n == 0 {
			break
		}
	}
	fmt.Fprintf(env.Stderr, "heron fix: applied %d fixes\n", total)
	if len(left) > 0 {
		printDiags(env.Stdout, env, s, left)
		return 1
	}
	return 0
}

// editsIn reports whether every edit of a fix is in one of the files.
func editsIn(fx *diag.Fix, files map[string]bool) bool {
	for _, e := range fx.Edits {
		if !files[e.File] {
			return false
		}
	}
	return len(fx.Edits) > 0
}
