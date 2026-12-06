//go:build windows

package proc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #3461: on Windows Args reads command lines without ps, which Windows does
// not have: this test binary is found by its own name, with its pid and its
// arguments, and an image is matched with or without .exe, in any case.
//
// What it costs when this fails: every start and up on Windows is refused for
// the machine's claude command lines, so no agent starts (launch_check.go).
func TestWindowsArgsFindThisProcessWithoutPs(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program := strings.TrimSuffix(filepath.Base(exe), ".exe")
	got, err := Args(t.Context(), program)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range got {
		if a.PID == os.Getpid() {
			found = len(a.Argv) == len(os.Args) && strings.Contains(a.Argv[0], program)
		}
	}
	if !found {
		t.Errorf("this process (%d, %q) is not among %+v", os.Getpid(), program, got)
	}
	for name, want := range map[string]bool{"claude.exe": true, "Claude.EXE": true, "claude": true, "claude-code.exe": false, "node.exe": false} {
		if isImage(name, "claude") != want {
			t.Errorf("isImage(%q, claude) = %v", name, !want)
		}
	}
}

// #3461: an npm install of claude runs as node.exe with the package's
// cli.js in its arguments, by the shim or by hand: that line counts, from
// cli.js on, so the runtime reads its flags; a plain node.exe does not.
//
// What it costs when this fails: a start on Windows misses a claude already
// holding a session, and two processes open one transcript (R4).
func TestANodeLineCountsOnlyWithClaudesEntry(t *testing.T) {
	cli := `C:\Users\a\AppData\Roaming\npm\node_modules\@anthropic-ai\claude-code\cli.js`
	got, ok := programLine("node.exe", []string{`C:\Program Files\nodejs\node.exe`, "--no-warnings", cli, "--resume", "x"}, "claude")
	if !ok || len(got) != 3 || got[0] != cli || got[1] != "--resume" {
		t.Errorf("a node line with claude's cli.js: %q %v", got, ok)
	}
	for _, argv := range [][]string{
		{"node.exe", "server.js"},
		{"node.exe", `C:\x\node_modules\@anthropic-ai\claude-code-other\cli.js`},
		{"node.exe"},
	} {
		if got, ok := programLine("node.exe", argv, "claude"); ok {
			t.Errorf("%q counted as claude's: %q", argv, got)
		}
	}
	if got, ok := programLine("claude.exe", []string{"claude.exe", "-r", "x"}, "claude"); !ok || len(got) != 3 {
		t.Errorf("claude's own image: %q %v", got, ok)
	}
}
