//go:build cgo

package acceptance

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// On a real Engine, engine stop --pause-first with a session a person
// started by hand in helper's folder names it, pauses neither agent that is
// at its prompt and leaves the Engine up, dry or not. Once that session has
// ended the same line pauses both and stops the Engine.
//
// What it costs when this fails: the Engine stops under a session nothing
// pauses or closes, and every tool call in it is refused.
func TestAPauseFirstStopOfARealEngineNamesASessionItWouldLeaveOpen(t *testing.T) {
	t.Parallel()
	f := eventFleet(t, `helper  = { kind = "builder", start = "on-demand", repo = "me/tidy" }`, noSafetyRound, nil)
	engine := engineclient.AtSocket(filepath.Join(f.env["XDG_STATE_HOME"], "skein"))
	helper := filepath.Join(f.agents, "helper")
	startedByHand(t, f.env, helper)
	for _, last := range []string{"--dry-run", "--apply"} {
		r := f.run("engine", "stop", "--pause-first", last)
		if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "the Engine was not stopped, and no agent was paused: helper runs outside skein's launcher") {
			t.Errorf("engine stop --pause-first %s: exit %d, want it refused, naming helper:\n%s", last, r.Code, r.Out())
		}
		if c := calls(t, f.env); strings.Contains(c, "kill-session") {
			t.Fatalf("engine stop --pause-first %s closed a session:\n%s", last, c)
		}
		if err := engine.Up(t.Context()); err != nil {
			t.Fatalf("the Engine after engine stop --pause-first %s: %v\n%s", last, err, enginetest.Output(f.env))
		}
	}

	editList(t, f.env, func(e map[string]any) bool { return e["cwd"] != helper })
	r := f.run("engine", "stop", "--pause-first", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "the Engine is stopped until") {
		t.Errorf("engine stop --pause-first once helper's session ended: exit %d:\n%s\nthe Engine said:\n%s", r.Code, r.Out(), enginetest.Output(f.env))
	}
	for _, a := range []string{"lead", "builder-1"} {
		if !strings.Contains(calls(t, f.env), "kill-session -t =tidy_"+a) {
			t.Errorf("%s was not paused before the Engine stopped:\n%s", a, calls(t, f.env))
		}
	}
	if err := engine.Up(t.Context()); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the Engine after its stop: %v, want it down", err)
	}
}

// startedByHand has claude list a session in folder that no launcher holds,
// beside the ones it lists: one a person started there, in this test's
// process.
func startedByHand(t *testing.T, env map[string]string, folder string) {
	t.Helper()
	list := filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json")
	var es []map[string]any
	if err := json.Unmarshal([]byte(readFile(list)), &es); err != nil || len(es) == 0 {
		t.Fatalf("claude's list holds no session to copy (%v):\n%s", err, readFile(list))
	}
	e := maps.Clone(es[0])
	e["sessionId"], e["pid"] = "33333333-3333-4333-8333-333333333333", os.Getpid()
	e["cwd"], e["name"] = folder, filepath.Base(folder)
	b, err := json.Marshal(append(es, e))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, list, string(b))
}

// On a real Engine, engine stop --pause-first of a fleet whose loop does not
// end as it is told, a planted hang given the 30 s the Engine gives any loop,
// says whose loop it waits for and how long that has, and ends 0 with the
// Engine down. The pause of its last agent has the Engine let the fleet go,
// so its loop is already ending as the stop comes.
//
// What it costs when this fails: a stop the Engine took, and is carrying
// out, exits 1 after 10 s, and a restart starts nothing.
func TestAStopOfARealEngineWaitsOutALoopStillEnding(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	env[loopFaultEnv] = "tidy=hang:30s"
	enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	handedOver(t, env, run)
	r := run("engine", "stop", "--pause-first", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "waiting for tidy's loop to end, which the Engine gives up to 35s") || !strings.Contains(r.Out(), "the Engine is stopped until") {
		t.Errorf("engine stop --pause-first with a loop still ending: exit %d, want 0, saying whose loop it waits for:\n%s\nthe Engine said:\n%s", r.Code, r.Out(), enginetest.Output(env))
	}
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	if err := engineclient.AtSocket(state).Up(t.Context()); !errors.Is(err, spec.ErrEngineDown) {
		// the stop returns only once the socket refuses and the lock is free, so
		// who answers or holds it now is what there is to name
		time.Sleep(10 * time.Second)
		t.Errorf("the Engine after its stop: %v, want it down\nasked again 10 s on: %v\nthe lock's note: %s\nthe stop said:\n%s\nthe Engine said:\n%s",
			err, engineclient.AtSocket(state).Up(t.Context()), readFile(filepath.Join(state, spec.EngineLockName+".note")), r.Out(), enginetest.Output(env))
	}
}
