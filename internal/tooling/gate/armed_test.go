package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// oldArm is a doc line that names the Makefile's way to arm or check the hooks.
var oldArm = regexp.MustCompile(`make (hooks|armed)\b`)

// armWays is what in a clone's tree arms its hooks or checks them some other way than
// hatch's: a Makefile, whose old hooks and armed targets set and read core.hooksPath =
// hooks, a Taskfile line that sets or reads core.hooksPath itself, or a doc of docs that
// names make hooks or make armed.
func armWays(t *testing.T, dir string, docs []string) []string {
	t.Helper()
	var ways []string
	if _, err := os.Stat(filepath.Join(dir, "Makefile")); err == nil {
		ways = append(ways, "a Makefile, whose hooks and armed targets arm the old way")
	}
	for _, name := range append([]string{"Taskfile.yml"}, docs...) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if !os.IsNotExist(err) {
				t.Fatal(err)
			}
			continue
		}
		switch {
		case name == "Taskfile.yml" && strings.Contains(string(b), "core.hooksPath"):
			ways = append(ways, "a Taskfile line that sets or reads core.hooksPath itself")
		case name != "Taskfile.yml" && oldArm.Match(b):
			ways = append(ways, name+" names make hooks or make armed")
		}
	}
	return ways
}

// Test (#3457, e2e's 25j finding on #4021): a clone is armed one way, hatch's. task hooks
// runs hatch hook arm, the armed member runs hatch hook armed, and AGENTS.md names task
// hooks as the arm step. Nothing arms or checks the hooks another way: no Makefile, whose
// make hooks set core.hooksPath = hooks and whose make armed passed a clone task armed
// fails; no Taskfile line that sets core.hooksPath; no doc that names make hooks or make
// armed. The control is a planted clone with a Makefile and a doc naming make armed, each
// named.
//
// What it costs when this fails: a clone armed the way one file says passes its check and
// fails the other's, and a push to main of a tree not proven goes red on armed.
func TestAClonesHooksAreArmedOneWay(t *testing.T) {
	t.Parallel()
	tf := read(t, "Taskfile.yml")
	for _, want := range []string{"cmds: ['{{.HATCH}} hook arm']", "CMD: '{{.HATCH}} hook armed'"} {
		if !strings.Contains(tf, want) {
			t.Errorf("the Taskfile does not run %s", want)
		}
	}
	if !strings.Contains(read(t, "AGENTS.md"), "`task hooks` (`hatch hook arm`), once per clone, the one way to arm it") {
		t.Error("AGENTS.md does not name task hooks as the one way to arm a clone")
	}
	docs := []string{"AGENTS.md", "README.md", "docs/releasing.md", "docs/extending.md", "internal/README.md"}
	if ways := armWays(t, root(t), docs); len(ways) > 0 {
		t.Errorf("the clone arms its hooks another way: %s", strings.Join(ways, "; "))
	}
	plant := t.TempDir()
	for name, text := range map[string]string{
		"Makefile":  "armed:\n\tgit config core.hooksPath\n",
		"README.md": "Run make armed.\n",
	} {
		if err := os.WriteFile(filepath.Join(plant, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if ways := armWays(t, plant, []string{"README.md"}); len(ways) != 2 {
		t.Errorf("a planted Makefile and a doc naming make armed: %v, want both named", ways)
	}
}
