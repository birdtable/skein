package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hatchPin is the version tools/hatch.mod pins, the one hatch the gate runs.
var hatchPin = regexp.MustCompile(`(?m)^\s*(?:require\s+)?github\.com/birdtable/hatch (v\S+)`)

// hatch is the pinned hatch, installed once per run outside the clone.
func hatch(t *testing.T) string {
	t.Helper()
	mod, err := os.ReadFile(filepath.Join(root(t), "tools", "hatch.mod"))
	if err != nil {
		t.Fatal(err)
	}
	m := hatchPin.FindSubmatch(mod)
	if m == nil {
		t.Fatal("tools/hatch.mod pins no github.com/birdtable/hatch")
	}
	return isolate.Tool(t, "hatch", "github.com/birdtable/hatch/cmd/hatch@"+string(m[1]))
}

// hatchNames runs hatch names in dir over the list lines, written to a file
// outside the tree as hatch asks, with args after --list, and stdin when it
// is not "": hatch's output and exit code.
func hatchNames(t *testing.T, dir string, list []string, stdin string, args ...string) (string, int) {
	t.Helper()
	bin := hatch(t)
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tmp, "r7.list")
	if err := os.WriteFile(path, []byte(strings.Join(list, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return isolate.Exec(t, dir, hostFreeEnv(), stdin, bin, append([]string{"names", "--list", path}, args...)...)
}

// git runs git in dir with git's repository variables left out,
// failing the test on a non-zero exit, and is its output.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, code := isolate.Exec(t, dir, hostFreeEnv(), "", "git", args...)
	if code != 0 {
		t.Fatalf("git %v: exit %d\n%s", args, code, out)
	}
	return out
}
