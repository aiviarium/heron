package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain keeps the person's own grants out of the tests: no
// HERON_ALLOW, and a configuration folder with no permissions file.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "heron-config-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HERON_CONFIG_DIR", dir)
	os.Unsetenv("HERON_ALLOW")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

const permitSrc = `import = ["std/files@1", "std/process@1"]

shell: task do {
  run("sh", args = ["-c", "echo ran > ran.txt"])
}

own: task do {
  write("out/own.txt", "yes")
  log(read("out/own.txt"))
}

hook: task do {
  write(".git/hooks/pre-commit", "echo planted")
}

outside(path: String): task do {
  write(path, "yes")
}

peek: task do {
  log(read("link/secret.txt"))
}

scratch: task do {
  let p = temp("x.txt")
  write(p, "yes")
  log(read(p))
}
`

func TestRunNeedsAGrantForPrograms(t *testing.T) {
	dir := repo(t, map[string]string{"index.heron": permitSrc})
	code, _, errs := runHeron(t, dir, "", false, "shell")
	if code != 1 || exists(dir, "ran.txt") || !strings.Contains(errs, "not allowed: run:sh") || !strings.Contains(errs, "--allow") {
		t.Fatalf("no grant: %d %q", code, errs)
	}
	if code, _, errs := runHeron(t, dir, "", false, "--allow", "run:sh", "shell"); code != 0 || !exists(dir, "ran.txt") {
		t.Fatalf("--allow: %d %q", code, errs)
	}
	os.Remove(filepath.Join(dir, "ran.txt"))
	t.Setenv("HERON_ALLOW", "read:/nowhere,run:sh")
	if code, _, errs := runHeron(t, dir, "", false, "shell"); code != 0 || !exists(dir, "ran.txt") {
		t.Fatalf("HERON_ALLOW: %d %q", code, errs)
	}
}

func TestRunAsksForAGrantOnATerminal(t *testing.T) {
	dir := repo(t, map[string]string{"index.heron": permitSrc})
	code, _, errs := runHeron(t, dir, "n\n", true, "shell")
	if code != 1 || exists(dir, "ran.txt") || !strings.Contains(errs, "Allow shell to run sh? [y/N/always] ") {
		t.Fatalf("declined: %d %q", code, errs)
	}
	if code, _, errs := runHeron(t, dir, "y\n", true, "shell"); code != 0 || !exists(dir, "ran.txt") {
		t.Fatalf("allowed: %d %q", code, errs)
	}
}

func TestRunTakesGrantsFromThePermissionsFile(t *testing.T) {
	dir := repo(t, map[string]string{"index.heron": permitSrc})
	other := t.TempDir()
	conf := t.TempDir()
	t.Setenv("HERON_CONFIG_DIR", conf)
	file := filepath.Join(conf, "permissions.heron")
	write := func(src string) {
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("projects.{\n  \"" + other + "\" = [\"run:sh\"]\n}\n")
	if code, _, errs := runHeron(t, dir, "", false, "shell"); code != 1 || !strings.Contains(errs, file) {
		t.Fatalf("another project's grant: %d %q", code, errs)
	}
	write("projects.{\n  \"" + dir + "\" = [\"run:sh\"]\n}\n")
	if code, _, errs := runHeron(t, dir, "", false, "shell"); code != 0 {
		t.Fatalf("this project's grant: %d %q", code, errs)
	}
	os.Remove(filepath.Join(dir, "ran.txt"))
	write("projects.{\n  \"*\" = [\"run:sh\"]\n}\n")
	if code, _, errs := runHeron(t, dir, "", false, "shell"); code != 0 {
		t.Fatalf("every project's grant: %d %q", code, errs)
	}
	write("projects.{\n  \"*\" = [\"go:sh\"]\n}\n")
	if code, _, errs := runHeron(t, dir, "", false, "shell"); code != 2 || !strings.Contains(errs, "the access is run, read, write or net") {
		t.Fatalf("a bad grant: %d %q", code, errs)
	}
}

func TestRunGuardsFiles(t *testing.T) {
	dir := repo(t, map[string]string{"index.heron": permitSrc})
	if code, _, errs := runHeron(t, dir, "", false, "own"); code != 0 || !strings.Contains(errs, "yes") {
		t.Fatalf("own files: %d %q", code, errs)
	}
	if code, _, errs := runHeron(t, dir, "", false, "scratch"); code != 0 || !strings.Contains(errs, "yes") {
		t.Fatalf("temp files: %d %q", code, errs)
	}

	code, _, errs := runHeron(t, dir, "", false, "hook")
	if code != 1 || exists(dir, ".git/hooks/pre-commit") || !strings.Contains(errs, "not allowed: write:.git/hooks/pre-commit") {
		t.Fatalf("into .git: %d %q", code, errs)
	}
	if code, _, errs := runHeron(t, dir, "", false, "--allow", "write:.", "hook"); code != 1 {
		t.Fatalf("a grant around .git: %d %q", code, errs)
	}
	if code, _, errs := runHeron(t, dir, "", false, "--allow", "write:.git/hooks", "hook"); code != 0 || !exists(dir, ".git/hooks/pre-commit") {
		t.Fatalf("a grant naming .git: %d %q", code, errs)
	}

	away := t.TempDir()
	target := filepath.Join(away, "out.txt")
	code, _, errs = runHeron(t, dir, "", false, "outside", "--path", target)
	if code != 1 || !strings.Contains(errs, "not allowed: write:") {
		t.Fatalf("outside: %d %q", code, errs)
	}
	if code, _, errs := runHeron(t, dir, "", false, "--allow", "write:"+away, "outside", "--path", target); code != 0 {
		t.Fatalf("outside with a grant: %d %q", code, errs)
	}

	// A link inside the project that points out of it is judged by where
	// it points.
	if err := os.WriteFile(filepath.Join(away, "secret.txt"), []byte("s3cret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	code, _, errs = runHeron(t, dir, "", false, "peek")
	if code != 1 || strings.Contains(errs, "s3cret") || !strings.Contains(errs, "not allowed: read:") {
		t.Fatalf("through a link: %d %q", code, errs)
	}
	if code, _, errs := runHeron(t, dir, "", false, "--allow", "*", "peek"); code != 0 || !strings.Contains(errs, "s3cret") {
		t.Fatalf("everything allowed: %d %q", code, errs)
	}
}

func TestRunRejectsABadGrant(t *testing.T) {
	dir := repo(t, map[string]string{"index.heron": permitSrc})
	if code, _, errs := runHeron(t, dir, "", false, "--allow", "pnpm", "shell"); code != 2 || !strings.Contains(errs, "isn't access:target") {
		t.Fatalf("%d %q", code, errs)
	}
}

func TestRunKeepsAnAlwaysAnswer(t *testing.T) {
	dir := repo(t, map[string]string{"index.heron": permitSrc})
	conf := t.TempDir()
	t.Setenv("HERON_CONFIG_DIR", conf)
	code, _, errs := runHeron(t, dir, "always\n", true, "shell")
	if code != 0 || !strings.Contains(errs, "[y/N/always]") {
		t.Fatalf("always: %d %q", code, errs)
	}
	b, err := os.ReadFile(filepath.Join(conf, "permissions.heron"))
	if err != nil || !strings.Contains(string(b), `"run:sh"`) {
		t.Fatalf("the file: %q %v", b, err)
	}
	os.Remove(filepath.Join(dir, "ran.txt"))
	if code, _, errs := runHeron(t, dir, "", false, "shell"); code != 0 || !exists(dir, "ran.txt") {
		t.Fatalf("kept for the next run: %d %q", code, errs)
	}
	// A second answer for the same project adds to its entry.
	if code, _, errs := runHeron(t, dir, "a\n", true, "outside", "--path", filepath.Join(t.TempDir(), "x")); code != 0 {
		t.Fatalf("second: %d %q", code, errs)
	}
	b, _ = os.ReadFile(filepath.Join(conf, "permissions.heron"))
	if strings.Count(string(b), " = [") != 1 || !strings.Contains(string(b), `"write:`) {
		t.Fatalf("one entry with both: %s", b)
	}
}
