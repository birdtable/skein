package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// endsByPid is a line that ends a process tree, or takes a handle on a process, by its pid alone.
var endsByPid = regexp.MustCompile(`\bEndTree\(|\bos\.FindProcess\(`)

// A test ends a process it holds no handle of only through standin.Noted, which signals the pid
// only while it has the start it was noted with.
//
// What it costs when this fails: the pid was given to another program in between, and the test
// ends that program, an agent's session or the Engine among them.
func TestATestEndsAProcessOnlyThroughNoted(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	list := exec.CommandContext(t.Context(), "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*_test.go")
	list.Dir, list.Env = root, testkit.Clean(os.Environ())
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for name := range strings.SplitSeq(strings.TrimRight(string(out), "\x00"), "\x00") {
		// standin is where the pid is checked, and this file spells what it refuses
		if strings.HasPrefix(name, "internal/tooling/standin/") || name == "internal/tooling/repo/noted_test.go" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if os.IsNotExist(err) {
			continue // deleted and not yet staged
		}
		if err != nil {
			t.Fatal(err)
		}
		read++
		for i, line := range strings.Split(string(b), "\n") {
			if endsByPid.MatchString(line) {
				t.Errorf("%s:%d ends a process by its pid: use standin.Note and Noted.End or Noted.Signal: %s",
					name, i+1, strings.TrimSpace(line))
			}
		}
	}
	if read < 100 {
		t.Fatalf("read %d test files: the guard looked at nothing", read)
	}
}
