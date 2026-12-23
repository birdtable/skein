package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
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
	// system, and names the folder its own way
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
