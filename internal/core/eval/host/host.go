// Package host supplies eval's capabilities from the operating system:
// processes through os/exec with an argument list, never a shell, files
// through os, requests through net/http, the process environment and the
// wall clock.
package host

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aiviarium/heron/internal/core/eval"
)

// Caps returns the real capabilities, with log lines going to log.
func Caps(log func(string)) eval.Caps {
	return eval.Caps{Processes: Processes{}, Files: Files{}, Env: Env{}, Clock: Clock{}, Net: Net{}, Log: log}
}

// Processes runs commands with os/exec.
type Processes struct{}

// Run starts a command, waits for it and returns its exit status and
// output. A non-zero exit is no error here; eval turns it into a throw.
func (Processes) Run(ctx context.Context, c eval.Command) (eval.Exit, error) {
	cmd := exec.CommandContext(ctx, c.Path, c.Args...)
	cmd.Env, cmd.Dir = c.Env, c.Dir
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return eval.Exit{Code: ee.ExitCode(), Stdout: out.Bytes(), Stderr: errb.Bytes()}, nil
	}
	if err != nil {
		return eval.Exit{}, err
	}
	return eval.Exit{Stdout: out.Bytes(), Stderr: errb.Bytes()}, nil
}

// Files reads and writes the file system.
type Files struct{}

// Read reads a file.
func (Files) Read(p string) ([]byte, error) { return os.ReadFile(p) }

// Write writes a file, making its directory.
func (Files) Write(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// TempDir makes a directory for the run's temp(…) files.
func (Files) TempDir() (string, error) { return os.MkdirTemp("", "heron-run-") }

// RemoveAll removes a path and what it holds.
func (Files) RemoveAll(p string) error { return os.RemoveAll(p) }

// List returns the files under a folder, at any depth, as slash paths
// from it, sorted. Symbolic links are listed, not followed.
func (Files) List(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out, err
}

// Net sends requests with net/http and gives up after a minute. It
// doesn't follow redirects: eval does, asking its Permit about each host.
type Net struct{}

var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Do sends a request and reads the whole response.
func (Net) Do(ctx context.Context, r eval.Request) (eval.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, r.URL, body)
	if err != nil {
		return eval.Response{}, err
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "heron")
	}
	resp, err := client.Do(req)
	if err != nil {
		return eval.Response{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return eval.Response{}, err
	}
	h := map[string]string{}
	for k, v := range resp.Header {
		h[k] = strings.Join(v, ", ")
	}
	return eval.Response{Status: resp.StatusCode, Headers: h, Body: b}, nil
}

// Env is the process environment.
type Env struct{}

// Environ returns the environment as KEY=value.
func (Env) Environ() []string { return os.Environ() }

// Clock is the wall clock.
type Clock struct{}

// Now returns the current time.
func (Clock) Now() time.Time { return time.Now() }
