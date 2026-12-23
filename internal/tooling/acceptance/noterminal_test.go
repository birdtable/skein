package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #137, through the binary, which here has no terminal on any stream: bare
// skein prints the help, as before the menu, and a dry run ends on its
// --apply line and asks nothing, so it writes nothing and exits at once.
//
// What it costs when this fails: a script or an agent that runs skein waits
// on a menu or an "Apply?" nobody will answer.
func TestWithNoTerminalSkeinAsksNothing(t *testing.T) {
	t.Parallel()
	dir, _, run := fleetMachine(t)
	if r := run(); r.Code != 0 || !strings.Contains(r.Stdout, "USAGE") || strings.Contains(r.Out(), "What would you like to do?") {
		t.Errorf("bare skein: exit %d:\n%s", r.Code, r.Out())
	}
	r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy")
	if r.Code != 0 || strings.Contains(r.Out(), "Apply?") || !strings.Contains(r.Out(), "skein fleet init --fleet tidy --repo me/tidy --apply") {
		t.Errorf("init's dry run: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(filepath.Join(dir, "skein.toml")); err == nil {
		t.Error("a dry run with no terminal wrote skein.toml")
	}
}
