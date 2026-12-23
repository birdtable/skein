package acceptance

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// An up --apply --watch leaves down what stop --all stood down. The stop has
// the Engine let the fleet go and holds each agent in the fleet's holds; handed
// back, every round of the watch plans each as held and starts nothing, and only
// a person's up --apply releases them, which starts all three again. start
// NAME --apply releases its one. A dry stop holds nothing: that is
// TestADryStopHoldsNothing's.
//
// What it costs when this fails: the operator stands the fleet down for
// the night and the watch starts every agent again seconds after its
// close, as it did in the live trial.
func TestAWatchLeavesDownWhatAStopStoodDown(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	// the worker, which reads this from its Engine, looks for a change every
	// 250 ms, not every 2 s, so its rounds come soon after the stop's closes land
	env["SKEIN_WATCH_POLL"] = "250ms"
	enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--agents", "3", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	for _, a := range []string{"lead", "builder", "e2e"} {
		pushed(t, filepath.Join(agents, a))
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	starts := func() int { return strings.Count(calls(t, env), "new-session") }
	// the lead starts first and the two under it once it is at its prompt:
	// an up a round, at most three
	for i := 0; i < 3 && starts() < 3; i++ {
		if r := run("fleet", "start", "--apply"); r.Code != 0 {
			t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
		}
	}
	if starts() != 3 {
		t.Fatalf("the team did not start:\n%s", calls(t, env))
	}
	log := keptByTheEngine(t, dir, env, run)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("%s did not happen:\n%s\n%s", what, log(), calls(t, env))
	}
	until("the watch's first round", func() bool { return strings.Contains(log(), "the watch started") })

	done := clitest.ClaudeHooks(t, env, "tidy")
	r := run("fleet", "stop", "--apply", "--wait", "20s")
	done()
	if r.Code != 0 || !strings.Contains(r.Out(), "3 stood down clean") || !strings.Contains(r.Out(), "held builder, e2e, lead down: a running watch leaves them down until skein fleet start --apply") {
		t.Fatalf("stop --all --apply: exit %d:\n%s", r.Code, r.Out())
	}
	// a person's stop of the whole fleet has the Engine let it go, so the
	// watch is handed back while the holds stand: its first round sees all
	// three closed, and up --watch releases none of them
	log = keptByTheEngine(t, dir, env, run)
	until("a round with all three held", func() bool {
		return strings.Count(log(), "held down by skein fleet stop") >= 3
	})
	if n := starts(); n != 3 {
		t.Fatalf("the watch started %d again after the stop:\n%s\n%s", n-3, log(), calls(t, env))
	}
	// The watch never releases a hold, so it names a person's up
	// --apply, not the command that is running
	if out := log(); strings.Contains(out, "skein fleet start --apply starts it again") || !strings.Contains(out, "the watch leaves it down; skein fleet start --apply, without --watch, starts it again") {
		t.Errorf("the watch's held lines:\n%s", out)
	}
	// the watch leaves them; a person's plan counts the lead as the start
	// up --apply makes, and the two behind it wait their turn
	if r := run("fleet", "start", "-n"); r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "1 to start, 2 queued") || strings.Count(r.Out(), "held down by skein fleet stop") != 1 {
		t.Errorf("plan: exit %d:\n%s", r.Code, r.Out())
	}

	// a person releases the holds while the rounds go on: the fleet's one
	// worker takes the Commands and its rounds in turn, so none is started twice
	if r := run("agent", "start", "lead", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "lead, held down by a stop") {
		t.Fatalf("start lead --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "builder, e2e, held down by a stop") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	until("the two others' starts", func() bool { return starts() >= 6 })
	if n := starts(); n != 6 {
		t.Errorf("%d sessions started in all, not the three and the three again:\n%s", n, calls(t, env))
	}
	if r := run("fleet", "start", "-n"); strings.Contains(r.Out(), "held down by skein agent stop") {
		t.Errorf("the holds outlived up --apply:\n%s", r.Out())
	}
}

// oneBuilder is a one-agent project whose builder is pushed and whose setup
// is applied. Each case calls it for a home of its own, since the holds
// live in the home.
func oneBuilder(t *testing.T) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	return dir, env, run
}
