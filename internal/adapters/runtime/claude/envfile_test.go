package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
	// system, and names the folder as shellDir writes it
	if first, _, _ := strings.Cut(string(out), ":"); first != shellDir(dir, filepath.Separator) {
		t.Errorf("the PATH sourced starts %q, want %q (all: %s)", first, shellDir(dir, filepath.Separator), out)
	}
	if err := putPath("", []string{dir}); err != nil {
		t.Errorf("no env file: %v, want nothing written and no error", err)
	}
}

// A folder is written in the env file as the POSIX shell that sources it
// names it: on a system whose separator is \, a drive's folder by the
// drive's mount, and on any other system as it is, a \ in its name kept.
//
// What it costs when this fails: on a system with drives the shell splits
// C:\... at its colon, the shim's folder is on no PATH, and an agent's
// calls of the forge go uncounted past the rate guard.
func TestAFolderIsWrittenAsTheShellThatReadsTheEnvFileNamesIt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		dir  string
		sep  rune
		want string
	}{
		{`C:\Users\someone\AppData\Local\skein\shims`, '\\', "/c/Users/someone/AppData/Local/skein/shims"},
		{`d:\acme\it's bin`, '\\', "/d/acme/it's bin"},
		{`C:/Users/someone/shims`, '\\', "/c/Users/someone/shims"},
		{`\\someone\share\shims`, '\\', "//someone/share/shims"},
		{"/home/someone/.local/state/skein/shims", '/', "/home/someone/.local/state/skein/shims"},
		{`/home/someone/a\b`, '/', `/home/someone/a\b`},
		{"C:/odd/unix/folder", '/', "C:/odd/unix/folder"},
	}
	if len(cases) == 0 {
		t.Fatal("no case was read")
	}
	for _, tc := range cases {
		if got := shellDir(tc.dir, tc.sep); got != tc.want {
			t.Errorf("shellDir(%q, %q) = %q, want %q", tc.dir, tc.sep, got, tc.want)
		}
	}
}
