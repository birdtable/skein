package acceptance

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// fullAutoRestart is the restart bound's part of the full-auto case: an agent that goes down by
// itself after each start is started again, until it has gone down restart_max times in
// restart_window; then it is held until skein start names it, and its lead is told once, so a
// start that fails every time is not made again every round all night.
func fullAutoRestart(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	roster, body, agents := leadFleet(t, dir, env, run, "", "every = \"10s\"\nrestart_max = 2\nrestart_window = \"2h\"\nrestart_gap = \"1s\"\n")
	f, err := formation.Parse(roster, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	most, _, gap := f.RestartBound()
	// the first start, by name: a restart waits on no parent's prompt, and neither does this
	if r := run("start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	// its lead runs, at its prompt after a turn: the restarts wait on that
	if r := run("start", "lead", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start lead: exit %d:\n%s", r.Code, r.Out())
	}
	hadATurn(t, env, "tidy", "lead", filepath.Join(agents, "lead"))
	for i := 1; i < most; i++ {
		// each start left tidy kept by the Engine, whose round would start
		// builder again before the case's own up: the case makes each start
		unkept(t, run)
		downByItself(t, env, "builder", filepath.Join(agents, "builder"))
		pauseFor(t, gap<<(i-1))
		if r := upApplied(t, run); r.Code != 0 || !strings.Contains(r.Out(), "started 1") || strings.Contains(r.Out(), plan.RestartHeld) {
			t.Fatalf("start %d of %d, after builder went down: exit %d:\n%s", i+1, most, r.Code, r.Out())
		}
	}
	unkept(t, run)
	downByItself(t, env, "builder", filepath.Join(agents, "builder"))
	r := run("plan")
	if !strings.Contains(r.Out(), plan.RestartHeld) || !strings.Contains(r.Out(), "skein start starts it") {
		t.Fatalf("after %d starts that each went down, the plan does not hold builder:\n%s", most, r.Out())
	}

	// the Engine's round holds it and tells its lead, once
	engine := engineOwns(t, env, roster)
	told := noticesWhere(t, engine, 2*time.Minute, func(n spec.Notice) bool {
		return n.Agent == "builder" && n.To == "lead" && strings.Contains(n.Ask, "held by the restart bound")
	})
	if told != 1 {
		t.Fatalf("the lead was told of builder's hold %d times, want once", told)
	}
	if r := run("plan"); !strings.Contains(r.Out(), plan.RestartHeld) {
		t.Errorf("the Engine's round started builder past its bound:\n%s", r.Out())
	}
}

// unkept takes tidy back from the Engine's rounds, its agents left running.
func unkept(t *testing.T, run func(...string) clitest.Result) {
	t.Helper()
	if r := run("down", "--apply"); r.Code != 0 {
		t.Fatalf("down --apply: exit %d:\n%s", r.Code, r.Out())
	}
}
