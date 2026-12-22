package repo

import (
	"regexp"
	"strings"
	"testing"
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
	read := 0
	for name, f := range repoTree(t) {
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		// standin is where the pid is checked, and this file spells what it refuses
		if strings.HasPrefix(name, "internal/tooling/standin/") || name == "internal/tooling/repo/noted_test.go" {
			continue
		}
		read++
		for i, line := range strings.Split(string(f.Data), "\n") {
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
