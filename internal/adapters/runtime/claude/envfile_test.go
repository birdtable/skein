package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestASessionStartPutsTheShimFirstOnThePath: a SessionStart reply's Path
// is an export in the env file Claude sources before each Bash command,
// written once however often the session starts, so that file sourced puts
// the folder first on the PATH, a quote in its name kept.
//
// What it costs when this fails: the shim is never on an agent's PATH, so
// no call of the forge is counted, or a second start doubles the PATH.
func TestASessionStartPutsTheShimFirstOnThePath(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "it's bin")
	file := filepath.Join(t.TempDir(), "env.sh")
	for range 2 {
		if err := putPath(file, []string{dir}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "export PATH="); n != 1 {
		t.Fatalf("the env file holds %d exports, want 1:\n%s", n, b)
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), sh, "-c", `. "$1" && printf %s "$PATH"`, "sh", file).Output() //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	// the shell that sources the file splits its PATH at a colon on every
	// system, and names the folder as go-shell's ShellPath does
	want, err := shell.ShellPath(shell.LocalSystem(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if first, _, _ := strings.Cut(string(out), ":"); first != want {
		t.Errorf("the PATH sourced starts %q, want %q (all: %s)", first, want, out)
	}
	if err := putPath("", []string{dir}); err != nil {
		t.Errorf("no env file: %v, want nothing written and no error", err)
	}
}

// A folder the env file's shell can't read back from a line of it is refused,
// named, and nothing is written.
//
// What it costs when this fails: the export splits or ends early, the shim's
// folder is on no PATH, and an agent's calls of the forge go uncounted past
// the rate guard.
func TestAFolderTheEnvFileCannotHoldIsRefused(t *testing.T) {
	t.Parallel()
	file := filepath.Join(isolate.TempDir(t), "env.sh")
	for _, dir := range []string{"", "two\nlines", "a\x00b"} {
		if err := putPath(file, []string{dir}); err == nil || !strings.Contains(err.Error(), "is no folder to put on the PATH") {
			t.Errorf("%q: %v, want it refused", dir, err)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the env file is there, %v; want nothing written", err)
	}
}
