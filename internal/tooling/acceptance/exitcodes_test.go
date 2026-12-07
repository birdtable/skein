package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
)

// Each exit code a command ends on is what a script was told it is, through
// the binary: 0 for a run that did what it could, a dry run that waits for a
// person included; 1 for a check that does not pass; 2 for a command line
// misread; 3 while another run holds the watch; 4 for a roster that won't
// load; 5 for a guard that held. The numbers are written out here on purpose:
// a script reads the number, not the name. 6, declined, is in the table and
// no command ends on it: a no at "Apply?" ends as its dry run did.
//
// What it costs when this fails: a script or an agent takes a refusal for a
// busy machine and tries again, or takes a failure for done.
func TestEachExitCodeIsWhatAScriptWasTold(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)

	asks := run("init", "--project", "tidy", "--repo", "me/tidy")
	if asks.Code != 0 || !strings.Contains(asks.Out(), "--apply") {
		t.Errorf("0, needs you: a dry run exits %d, want 0 with its --apply line:\n%s", asks.Code, asks.Out())
	}
	if _, err := os.Stat(filepath.Join(dir, "skein.toml")); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote skein.toml: %v", err)
	}
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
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
	expect("1, failed", 1, "broken.toml", "check", "--file", broken)
	expect("2, usage", 2, "unknown command", "nosuchcommand")
	expect("4, not ready", 4, "broken.toml", "status", "--file", broken)

	held, _, err := plan.LockWatchAs(context.Background(), filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "watch.lock"), time.Now(), plan.Watching{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Release() })
	expect("3, busy", 3, "watch runs already", "up", "--apply", "--watch", "--foreground")

	env["SKEIN_AGENT"] = "builder"
	expect("5, refused", 5, "a person's to give", "up", "--past-limit")

	if got := ending.Code(ending.Declined); got != 6 {
		t.Errorf("6, declined: the table gives %d", got)
	}
}
