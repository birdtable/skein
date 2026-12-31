// Package standin is skein's stand-in for the programs its tests never run:
// one Go program (./program), placed by go-testkit's fake under
// each program's name, whose handlers model what skein's adapters read of
// that program. It replaces the shell scripts under testdata/fake, which no
// Windows test could run.
//
// Each handler runs in the stand-in's own process: it reads its arguments,
// its environment and the files a test or another stand-in wrote, as the
// program would, and is handed them as a sys, never reading os itself. Place
// puts one where a test needs it; the test package runs under testkit's Main,
// which fake's build needs.
package standin

import (
	"io"
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"
)

// Program is the stand-in's main package, as fake.From takes it.
const Program = "github.com/birdtable/skein/internal/tooling/standin/program"

// sys is what a handler reads and writes of its process: what a program
// stood in for reads of its own.
type sys struct {
	env     func(string) string
	environ []string
	in      io.Reader
	out     io.Writer
	errOut  io.Writer
	stdout  *os.File // the stream a child left behind holds
}

// Handlers is each program's handler by name, and the hold: what the
// stand-in's main hands fake.Main, each given this process's sys.
func Handlers() map[string]func(arg string, args []string) (int, bool) {
	s := process()
	bind := func(h func(sys, []string) (int, bool)) func(string, []string) (int, bool) {
		return func(_ string, args []string) (int, bool) { return h(s, args) }
	}
	return map[string]func(string, []string) (int, bool){
		"claude":    bind(claude),
		"codex":     bind(codex),
		"gh":        bind(gh),
		"hatch":     bind(hatch),
		"launchctl": bind(launchctl),
		"orca":      bind(orca),
		"ssh":       bind(ssh),
		"superset":  bind(superset),
		"systemctl": bind(systemctl),
		"tmux":      bind(tmux),
		"hold":      bind(hold),
		"skein":     func(log string, args []string) (int, bool) { return skeinJob(s, log, args) },
	}
}

// Claude is the claude stand-in as a whole program, for ./claude: it answers
// args, or holds where it was started as what "left" leaves behind, and is the
// code to end with.
func Claude(args []string) int {
	h := claude
	if len(args) > 0 && args[0] == holdArg {
		h = hold
	}
	code, _ := h(process(), args)
	return code
}

// process is this process as a handler reads it.
func process() sys {
	return sys{
		env: os.Getenv, environ: os.Environ(), in: os.Stdin, //nolint:forbidigo // not a child's environment: the stand-in is a program, and its own is what it stands in to read and leaves its child
		out: os.Stdout, errOut: os.Stderr, stdout: os.Stdout, //nolint:forbidigo // the stand-in is a program: its streams are what it answers on
	}
}

// Place puts the stand-in for name in folder, under name, and is its path. A
// run of it lasts holdBound at most, not go-testkit's 10 minutes: a session's
// hold is such a run.
func Place(t testing.TB, folder, name string) string {
	t.Helper()
	return fake.From(Program).Within(holdBound).Program(t, folder, name, Steps(name)...)
}

// Warm builds the stand-in Place copies, once for the test binary, and is its
// path, empty when the build failed. A TestMain calls it before m.Run starts
// the tests' time limit, so the first test to place a stand-in does not pay a
// build of seconds on its own clock; a failed build fails that test's Place,
// which names it.
func Warm() string { return testkit.Build(Program).Path() }
