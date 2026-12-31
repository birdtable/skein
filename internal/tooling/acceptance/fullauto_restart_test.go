package acceptance

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// restartHeld begins the reason a plan gives for an agent held by the
// restart bound.
const restartHeld = "not started again: it went down by itself after each of its last"

// fullAutoRestart is the restart bound's part of the full-auto case: an agent that goes down by
// itself after each start is started again, until it has gone down restart_max times in
// restart_window; then it is held until skein agent start names it, and its lead is told once, so a
// start that fails every time is not made again every round all night.
func fullAutoRestart(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	roster, body, agents := leadFleet(t, dir, env, run, "", "every = \"10s\"\nrestart_max = 2\nrestart_window = \"2h\"\nrestart_gap = \"1s\"\n")
	f, err := rostertree.ParseRoster(roster, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	most, _, gap := f.RestartBound()
	// the first start, by name: a restart waits on no parent's prompt, and neither does this
	if r := run("agent", "start", "builder-1"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	// its lead runs, at its prompt after a turn: the restarts wait on that
	if r := run("agent", "start", "lead"); r.Code != 0 || !startedOrRuns(r, "lead") {
		t.Fatalf("start lead: exit %d:\n%s", r.Code, r.Out())
	}
	hadATurn(t, env, "tidy", "lead", filepath.Join(agents, "lead"))
	for i := 1; i < most; i++ {
		downByItself(t, env, "builder-1", filepath.Join(agents, "builder-1"))
		pauseFor(t, gap<<(i-1))
		if r := upApplied(t, run); r.Code != 0 || !strings.Contains(r.Out(), "1 started") || strings.Contains(r.Out(), restartHeld) {
			t.Fatalf("start %d of %d, after builder-1 went down: exit %d:\n%s", i+1, most, r.Code, r.Out())
		}
	}
	downByItself(t, env, "builder-1", filepath.Join(agents, "builder-1"))
	r := run("fleet", "start", "-n")
	if !strings.Contains(r.Out(), restartHeld) || !strings.Contains(r.Out(), "skein agent start starts it") {
		t.Fatalf("after %d starts that each went down, the plan does not hold builder-1:\n%s", most, r.Out())
	}

	// the Engine's round holds it and tells its lead, once
	keptByTheEngine(t, dir, env, run)
	engine := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein"))
	told := noticesWhere(t, engine, 2*time.Minute, func(n spec.Notice) bool {
		return n.Agent == "builder-1" && n.To == "lead" && strings.Contains(n.Ask, "held by the restart bound")
	})
	if told != 1 {
		t.Fatalf("the lead was told of builder-1's hold %d times, want once", told)
	}
	if r := run("fleet", "start", "-n"); !strings.Contains(r.Out(), restartHeld) {
		t.Errorf("the Engine's round started builder-1 past its bound:\n%s", r.Out())
	}
}
