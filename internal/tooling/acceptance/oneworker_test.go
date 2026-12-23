//go:build cgo

package acceptance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Through the built programs, on a fleet nobody handed to the Engine whose
// agents all sleep: a send wakes builder with its note, and a send from
// another shell, with another PATH, wakes builder-2 with its own. One
// worker answers both: the Engine starts tidy's once, and neither send is
// refused for the shell it came from.
//
// What it costs when this fails: a fleet's worker is changed for another
// between two commands, and the second send is refused while the first
// one's worker is still there.
func TestSendsToASleepingFleetAreDeliveredWithNoChangeOfWorker(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	asleep := strings.Replace(string(b), `repo = "me/tidy" }`+"\n", `repo = "me/tidy", start = "on-demand" }`+"\n"+
		`builder-2 = { kind = "builder", repo = "me/tidy", start = "on-demand" }`+"\n", 1)
	both := strings.Replace(asleep, "cap      = 1\n", "cap      = 2\n", 1) // init's cap holds the second agent back
	if err := os.WriteFile(roster, []byte(both), 0o600); err != nil || asleep == string(b) || both == asleep {
		t.Fatalf("the roster init wrote, %v:\n%s", err, b)
	}
	for _, a := range []string{"builder-1", "builder-2"} {
		pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", a))
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}

	if r := run("agent", "send", "builder-1", "ticket 41 is yours", "--apply"); r.Code != 0 {
		t.Fatalf("the first send: exit %d:\n%s\nthe Engine:\n%s", r.Code, r.Out(), enginetest.Output(env))
	}
	other := maps.Clone(env)
	other["PATH"] = isolate.TempDir(t) + string(os.PathListSeparator) + pathOf(env)
	if r := clitest.RunIn(t, dir, other, "agent", "send", "builder-2", "ticket 42 is yours", "--apply"); r.Code != 0 {
		t.Errorf("a send from another shell: exit %d:\n%s\nthe Engine:\n%s", r.Code, r.Out(), enginetest.Output(env))
	}
	c := calls(t, env)
	for agent, note := range map[string]string{"builder-1": "ticket 41 is yours", "builder-2": "ticket 42 is yours"} {
		if strings.Count(c, "new-session -d -s tidy_"+agent+" ") != 1 || !strings.Contains(c, note) {
			t.Errorf("%s was not started once with %q:\n%s", agent, note, c)
		}
	}
	if said := enginetest.Output(env); strings.Count(said, "tidy's loop starts") != 1 {
		t.Errorf("the Engine started tidy's worker %d times, want one worker for both sends:\n%s", strings.Count(said, "tidy's loop starts"), said)
	}
}

// pathOf is the PATH a case's commands run with: env's, or this process's.
func pathOf(env map[string]string) string {
	if p, ok := env["PATH"]; ok {
		return p
	}
	return os.Getenv("PATH")
}
