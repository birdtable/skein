package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hatchModule is hatch names at its pin (#3535). A-23 moves the pin to
// tools/hatch.mod; until then it is held here.
const hatchModule = "github.com/birdtable/hatch/cmd/hatch@v0.10.0"

// hatch is the pinned hatch, installed once per run outside the clone.
func hatch(t *testing.T) string {
	t.Helper()
	return isolate.Tool(t, "hatch", hatchModule)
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

// git runs git in dir with git's repository variables left out (B-656),
// failing the test on a non-zero exit, and is its output.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, code := isolate.Exec(t, dir, hostFreeEnv(), "", "git", args...)
	if code != 0 {
		t.Fatalf("git %v: exit %d\n%s", args, code, out)
	}
	return out
}
