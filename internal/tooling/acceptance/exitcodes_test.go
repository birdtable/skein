package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each exit code a command ends on is what a script was told it is, through
// the binary: 0 for a run that did what it could, a dry run included; 1 for a check that does not pass; 2 for a command line
// misread; 4 for a roster that won't load; 5 for a guard that held. 3, a park the
// Engine's worker refused while a round held the fleet's turn, has its case in
// cli/cmd (TestAParkGivesUpOnAHeldTurnInTime). The numbers are written out here on purpose:
// a script reads the number, not the name.
//
// What it costs when this fails: a script or an agent takes a refusal for a
// busy machine and tries again, or takes a failure for done.
func TestEachExitCodeIsWhatAScriptWasTold(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)

	dry := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--dry-run")
	if dry.Code != 0 || !strings.Contains(dry.Out(), "dry run, nothing written") {
		t.Errorf("0, done: a dry run exits %d, want 0 and that it wrote nothing:\n%s", dry.Code, dry.Out())
	}
	if _, err := os.Stat(filepath.Join(dir, "skein.toml")); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote skein.toml: %v", err)
	}
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("0, done: init --apply exits %d:\n%s", r.Code, r.Out())
	}

	broken := filepath.Join(dir, "broken.toml")
	if err := os.WriteFile(broken, []byte("this is not a roster\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	expect := func(what string, code int, says string, args ...string) {
		t.Helper()
		if r := run(args...); r.Code != code || !strings.Contains(r.Out(), says) {
			t.Errorf("%s: skein %s exits %d, want %d saying %q:\n%s", what, strings.Join(args, " "), r.Code, code, says, r.Out())
		}
	}
	expect("1, failed", 1, "broken.toml", "fleet", "check", "--file", broken)
	expect("2, usage", 2, "unknown command", "nosuchcommand")
	expect("4, not ready", 4, "broken.toml", "fleet", "show", "--file", broken)

	env["SKEIN_AGENT"] = "builder-1"
	expect("5, refused", 5, "a person's to give", "fleet", "start", "--past-limit", "--apply")
}
