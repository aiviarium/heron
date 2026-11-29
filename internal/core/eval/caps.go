package eval

import (
	"context"
	"time"
)

// Caps are the capabilities code reaches the world through. Eval itself
// does no I/O; package eval/host supplies the real ones, and tests supply
// fakes. A nil capability fails the call that needs it.
type Caps struct {
	Processes Processes
	Files     Files
	Env       Env
	Clock     Clock
	Net       Net
	// Log receives each line of log(…); nil drops them (they are still
	// recorded as events).
	Log func(line string)
}

// Processes starts processes. A command is always an argument list: the
// program and its arguments, never a line for a shell to split.
type Processes interface {
	Run(ctx context.Context, c Command) (Exit, error)
}

// Command is a process to start.
type Command struct {
	Path  string   // the program, looked up on PATH when it has no slash
	Args  []string // its arguments, without the program
	Env   []string // the whole environment, as KEY=value
	Dir   string   // the working directory
	Stdin []byte   // nil for no input
}

// Exit is a finished process.
type Exit struct {
	Code   int
	Stdout []byte
	Stderr []byte
}

// Files reads and writes files. Paths are absolute: eval joins relative
// ones to the machine's directory first.
type Files interface {
	Read(path string) ([]byte, error)
	Write(path string, data []byte) error
	// TempDir makes a new directory that belongs to the run.
	TempDir() (string, error)
	RemoveAll(path string) error
	// List returns the files under a folder, at any depth, as slash paths
	// from it, sorted.
	List(dir string) ([]string, error)
}

// Net sends HTTP requests, one at a time and without following redirects.
type Net interface {
	Do(ctx context.Context, r Request) (Response, error)
}

// Request is an HTTP request to send.
type Request struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte // nil for none
}

// Response is the answer to a request.
type Response struct {
	Status  int
	Headers map[string]string // each header's values joined with ", "
	Body    []byte
}

// Env is the environment processes inherit.
type Env interface {
	Environ() []string
}

// Clock is the only source of time.
type Clock interface {
	Now() time.Time
}

// FixedClock is a clock that always reads one time, for replayable runs.
type FixedClock time.Time

// Now returns the fixed time.
func (c FixedClock) Now() time.Time { return time.Time(c) }

// Access is what code asks to do with a target: start a program, or read
// or write a path.
type Access string

// The accesses a Permit decides on.
const (
	AccessRun   Access = "run"
	AccessRead  Access = "read"
	AccessWrite Access = "write"
	AccessNet   Access = "net"
)

// Permit decides whether the tree's code may reach a target: the program
// run names, the absolute path read, write and list name, or the host a
// request goes to. A non-nil error
// denies it, and its message becomes the thrown error's. The run's own
// temp(…) folder is never asked about. Heron's own steps, such as setup's
// installs, call the capabilities directly and are never asked either.
type Permit interface {
	Allow(access Access, target string) error
}
