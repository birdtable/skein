package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// ownsTidy is whether the Engine owns the fleet tidy.
func ownsTidy(t *testing.T, env map[string]string) bool {
	t.Helper()
	owned := engineFleets(t, env)
	return len(owned) == 1 && owned[0].Name == "tidy"
}

// The Engine looks after a fleet from its first start until no agent of it is
// meant to run, through the binary. The start of one agent brings the fleet
// in and leaves the agents nobody asked for off, which status says with why;
// the whole fleet's start starts them. One agent's stop leaves the fleet with
// the Engine, and so does a fleet stop that leaves an agent up over unsaved
// work, which exits 5 with the reason unsaved_work. The stop that leaves none
// up lets the fleet go.
//
// What it costs when this fails: starting one agent starts them all, an agent
// that falls after another's stop stays down, or a stopped fleet comes back.
func TestTheEngineLooksAfterAFleetUntilItsLastStop(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	env["SKEIN_WATCH_POLL"] = "250ms" // the worker's rounds come soon after a change
	enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--agents", "3", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	for _, a := range []string{"lead", "builder-1", "e2e"} {
		pushed(t, filepath.Join(agents, a))
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	starts := func() int { return strings.Count(calls(t, env), "new-session") }
	log := func() string { return readFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "watch.log")) }

	r := run("agent", "start", "lead", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "only lead was asked for; left off: ") || !ownsTidy(t, env) {
		t.Fatalf("agent start lead: exit %d, the Engine's list %+v:\n%s", r.Code, engineFleets(t, env), r.Out())
	}
	for end := time.Now().Add(30 * time.Second); !strings.Contains(log(), "the watch started") && time.Now().Before(end); {
		pauseFor(t, 100*time.Millisecond)
	}
	pauseFor(t, 3*time.Second) // rounds enough to start the others, were they to
	if n := starts(); n != 1 {
		t.Fatalf("the start of the lead started %d agents:\n%s\n%s", n, log(), calls(t, env))
	}
	if s := run("agent"); strings.Count(s.Out(), "nobody asked for this one") != 2 {
		t.Errorf("status does not say why builder-1 and e2e are off:\n%s", s.Out())
	}

	if r := run("fleet", "start", "--apply"); r.Code != 0 || strings.Count(r.Out(), "start at login: ") != 1 {
		t.Fatalf("fleet start: exit %d, want one line on start at login:\n%s", r.Code, r.Out())
	}
	for end := time.Now().Add(time.Minute); starts() < 3 && time.Now().Before(end); {
		pauseFor(t, 100*time.Millisecond)
	}
	if n := starts(); n != 3 {
		t.Fatalf("fleet start left %d agents started, want 3:\n%s\n%s", n, log(), calls(t, env))
	}

	defer clitest.ClaudeHooks(t, env, "tidy")()
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 || !ownsTidy(t, env) {
		t.Fatalf("agent stop builder-1: exit %d, the Engine's list %+v, want tidy still on it:\n%s", r.Code, engineFleets(t, env), r.Out())
	}

	unsaved := filepath.Join(agents, "e2e", "unsaved.txt")
	writeFile(t, unsaved, "not committed")
	r = run("fleet", "stop", "--apply", "--wait", "20s")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Stderr, "reason: unsaved_work") || !strings.Contains(r.Out(), "unsaved work") || !ownsTidy(t, env) {
		t.Fatalf("fleet stop with unsaved work: exit %d, the Engine's list %+v, want 5 and tidy still on it:\n%s", r.Code, engineFleets(t, env), r.Out())
	}
	if err := os.Remove(unsaved); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "stop", "--apply", "--wait", "20s"); r.Code != 0 || ownsTidy(t, env) {
		t.Fatalf("fleet stop: exit %d, the Engine's list %+v, want none:\n%s", r.Code, engineFleets(t, env), r.Out())
	}
	if n := starts(); n != 3 {
		t.Errorf("%d sessions started in all, want the three:\n%s\n%s", n, log(), calls(t, env))
	}
}

// The pause of the last agent running lets its fleet go, and its next start
// brings the fleet back.
//
// What it costs when this fails: the Engine never rests on a machine where
// every agent is paused, or a paused agent's start is one nothing looks after.
func TestThePauseOfTheLastAgentLetsTheFleetGo(t *testing.T) {
	t.Parallel()
	_, env, run := oneBuilder(t)
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 || !ownsTidy(t, env) {
		t.Fatalf("agent start: exit %d, the Engine's list %+v:\n%s", r.Code, engineFleets(t, env), r.Out())
	}
	if r := run("agent", "pause", "builder-1", "--apply", "--wait", "1m"); r.Code != 0 || ownsTidy(t, env) {
		t.Fatalf("agent pause: exit %d, the Engine's list %+v, want none:\n%s", r.Code, engineFleets(t, env), r.Out())
	}
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 || !ownsTidy(t, env) {
		t.Errorf("the paused agent's start: exit %d, the Engine's list %+v:\n%s", r.Code, engineFleets(t, env), r.Out())
	}
}
