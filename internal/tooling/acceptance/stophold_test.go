package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A running up --apply --watch leaves down what stop --all stood
// down. The stop holds each agent in stopped.json, every round of the watch
// after the closes plans each as held and starts nothing, and only a
// person's up --apply releases them, which starts all three again. start
// NAME --apply releases its one.
//
// What it costs when this fails: the operator stands the fleet down for
// the night and the watch starts every agent again seconds after its
// close, as it did in the live trial.
func TestAWatchLeavesDownWhatAStopStoodDown(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--team", "3", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	for _, a := range []string{"lead", "builder", "e2e"} {
		pushed(t, filepath.Join(agents, a))
	}
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	for range 3 {
		if r := run("up", "--apply"); r.Code != 0 {
			t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
		}
	}
	starts := func() int { return strings.Count(calls(t, env), "new-session") }
	if starts() != 3 {
		t.Fatalf("the team did not start:\n%s", calls(t, env))
	}
	w := clitest.Start(t, dir, env, "engine", "worker", "--apply", "--fleet", filepath.Join(dir, "skein.toml"))
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("%s did not happen:\n%s\n%s", what, w.Out(), calls(t, env))
	}
	until("the watch's first round", func() bool { return strings.Contains(w.Out(), "the watch started") })

	if r := run("stop", "--all"); r.Code != 0 || !strings.Contains(r.Out(), "would hold builder, e2e, lead down until skein up --apply") {
		t.Fatalf("dry: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "stopped.json")); err == nil {
		t.Fatal("a dry run held agents down")
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	r := run("stop", "--all", "--apply", "--wait", "20s")
	done()
	if r.Code != 0 || !strings.Contains(r.Out(), "3 stood down clean") || !strings.Contains(r.Out(), "held builder, e2e, lead down until skein up --apply") {
		t.Fatalf("stop --all --apply: exit %d:\n%s", r.Code, r.Out())
	}
	// the closes are runs.jsonl lines, each a trigger: rounds that see all three closed
	until("a round with all three held", func() bool {
		return strings.Count(w.Out(), "held down by skein stop --all") >= 3
	})
	if n := starts(); n != 3 {
		t.Fatalf("the watch started %d again after the stop:\n%s\n%s", n-3, w.Out(), calls(t, env))
	}
	// The watch never releases a hold, so it names a person's up
	// --apply, not the command that is running
	if out := w.Out(); strings.Contains(out, "skein up --apply starts it again") || !strings.Contains(out, "the watch leaves it down; skein up --apply, without --watch, starts it again") {
		t.Errorf("the watch's held lines:\n%s", out)
	}
	// the watch leaves them; a person's plan counts the lead as the start
	// up --apply makes, and the two behind it wait their turn
	if r := run("plan"); r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "1 to start, 2 queued") || strings.Count(r.Out(), "held down by skein stop --all") != 1 {
		t.Errorf("plan: exit %d:\n%s", r.Code, r.Out())
	}

	if r := run("start", "lead", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "lead, held down by a stop") {
		t.Fatalf("start lead --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("up", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "builder, e2e, held down by a stop") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	until("the rest started again", func() bool { return starts() >= 5 })
	if _, err := os.Stat(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "stopped.json")); err == nil {
		t.Error("the holds outlived up --apply")
	}
	w.Stop()
}

// run --apply takes the project's round lock as up and start do:
// while a watch's round holds it, run starts nothing, and once it
// is let go the instance starts.
//
// What it costs when this fails: run plans from the world a running
// watch's round is changing, and the two can both take the cap's last
// seat (or, for a lifecycle restart, start the same agent).
func TestRunWaitsForTheWatchsRound(t *testing.T) {
	t.Parallel()
	dir, env, run := oneBuilder(t)
	if r := run("run", "reviewer"); r.Code != 0 || !strings.Contains(r.Out(), "would start") {
		t.Fatalf("run dry: exit %d:\n%s", r.Code, r.Out())
	}
	lock, err := plan.LockRound(t.Context(), filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "round.lock"))
	if err != nil {
		t.Fatal(err)
	}
	starts := func() int { return strings.Count(calls(t, env), "new-session") }
	p := clitest.Start(t, dir, env, "run", "reviewer", "--apply")
	time.Sleep(1500 * time.Millisecond)
	if n := starts(); n != 0 {
		_ = lock.Release()
		t.Fatalf("run started %d during the watch's round:\n%s", n, p.Out())
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 || starts() != 1 {
		t.Fatalf("run after the round: exit %d, %d starts:\n%s", r.Code, starts(), r.Out())
	}
}

// stop writes its holds inside the project's round lock: while a
// watch's round holds it, stop --all --apply holds nothing and asks
// nothing, and once it is let go the holds are written and the stand-down
// goes on.
//
// What it costs when this fails: a round that read the holds before the
// stop wrote them, and what runs after its close, starts the agent the
// operator just stood down.
func TestAStopWaitsForTheWatchsRound(t *testing.T) {
	t.Parallel()
	dir, env, run := oneBuilder(t)
	if r := run("up", "--apply"); r.Code != 0 {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	held := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "stopped.json")
	lock, err := plan.LockRound(t.Context(), filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "round.lock"))
	if err != nil {
		t.Fatal(err)
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	p := clitest.Start(t, dir, env, "stop", "--all", "--apply", "--wait", "20s")
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(held); err == nil {
		_ = lock.Release()
		t.Fatalf("stop held agents down during the watch's round:\n%s", p.Out())
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 || !strings.Contains(r.Out(), "held builder down") {
		t.Fatalf("stop after the round: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(held); err != nil {
		t.Errorf("no hold after the stop: %v", err)
	}
}

// oneBuilder is the machine of the two round-lock cases: a one-agent project
// whose builder is pushed and whose setup is applied. Each case calls it for a
// home of its own, since the round lock and stopped.json live in the home.
func oneBuilder(t *testing.T) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	return dir, env, run
}
