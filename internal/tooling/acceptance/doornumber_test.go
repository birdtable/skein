//go:build cgo

package acceptance

import (
	"context"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// doorBuilt is the variable a build links to give the door another number
// (spec.doorBuilt), as a release that raises the door does.
const doorBuilt = "github.com/birdtable/skein/internal/kernel/spec.doorBuilt"

// doorMachine is a machine with no Engine, for a case that starts one of
// another door number: a state folder of its own and the service manager's fakes.
func doorMachine(t *testing.T) (string, map[string]string) {
	t.Helper()
	dir, env, _ := unkeptFleetMachine(t)
	env[clitest.VarState] = testkit.ShortDir(t) // the socket's path is held to its length
	env["SKEIN_FAKE_LAUNCHCTL_DIR"], env["SKEIN_FAKE_SYSTEMCTL_DIR"] = isolate.TempDir(t), isolate.TempDir(t)
	return dir, env
}

// A skein of door N+1 against a skein-engine of N, and a skein of N against
// a skein-engine of N+1, each two programs built at their numbers and
// running: a person's skein engine start ends failed with the door's own
// sentence, which names skein-engine and skein engine restart, and the hook
// in an agent's session refuses a push with the same sentence and lets any
// other tool call through, answered alone, as while a release installs. The
// Engine that ran before still runs and stops on its signal, and no
// service unit was loaded: neither side starts or restarts anything.
//
// What it costs when this fails: after an upgrade that raises the door, a
// skein and the Engine still running the release before talk past each
// other, or the refusal names something other than the Engine to restart,
// or the hook restarts the Engine under a running fleet.
func TestTwoBuildsOfAnotherDoorNumberRefuseEachOther(t *testing.T) {
	t.Parallel()
	n := spec.DoorVersion
	next := strconv.Itoa(n + 1)
	for _, c := range []struct {
		name                  string
		engineNext, skeinNext bool
		engine, skein         int
	}{
		{"a skein of N+1 against a skein-engine of N", false, true, n, n + 1},
		{"a skein of N against a skein-engine of N+1", true, false, n + 1, n},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir, env := doorMachine(t)
			launchctl, systemctl := env["SKEIN_FAKE_LAUNCHCTL_DIR"], env["SKEIN_FAKE_SYSTEMCTL_DIR"]
			writtenFleet(t, dir, "tidy", "me/tidy") // no Engine but the one the case starts at its own number
			folder := filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1")
			pushed(t, folder)

			units := func() map[string]string {
				all := tree(t, launchctl)
				maps.Copy(all, tree(t, systemctl))
				return all
			}
			before := units()

			engineBuild, skeinBuild, workerBuild := enginetest.Program, skeinProgram, skeinProgram
			if c.engineNext {
				engineBuild, workerBuild = engineBuild.X(doorBuilt, next), workerBuild.X(doorBuilt, next)
			}
			if c.skeinNext {
				skeinBuild = skeinBuild.X(doorBuilt, next)
			}
			release := isolate.TempDir(t) // the Engine's release, with its worker beside it
			engine := engineBuild.Install(t, release, "skein-engine")
			enginetest.Database.Install(t, release, spec.DatabaseProgram)
			workerBuild.Install(t, release, "skein")
			skein := skeinBuild.Install(t, isolate.TempDir(t), "skein")

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			p, _ := engineAnswering(ctx, t, engine, dir, env, spec.ErrDoorMismatch)
			sentence := reasons.DoorMismatch(strconv.Itoa(c.engine), strconv.Itoa(c.skein))
			if !strings.Contains(sentence, spec.EngineTitle) || !strings.Contains(sentence, reasons.RestartEngine()) {
				t.Fatalf("the door's sentence names neither the Engine nor the line to type: %s", sentence)
			}

			r := clitest.RunAt(t, skein, dir, env, "engine", "start", "--dry-run")
			if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), sentence) {
				t.Errorf("skein engine start: exit %d, want %d with %q:\n%s", r.Code, ending.Code(ending.Failed), sentence, r.Out())
			}

			agent := map[string]string{"SKEIN_FLEET": "tidy", "SKEIN_AGENT": "builder-1", "CLAUDE_PID": ""} // builder's session, as skein starts it
			maps.Copy(agent, env)
			tool := `{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","tool_name":"Bash","tool_input":{"command":"ls"}}`
			push := `{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","tool_name":"Bash","tool_input":{"command":"git push origin HEAD"}}`
			r = clitest.RunAtStdin(t, skein, folder, agent, push, "hook", "claude", "PreToolUse", "gate")
			if said := r.Out(); !strings.Contains(said, sentence+", so this tool call is refused") || (r.Code != 2 && !strings.Contains(said, `"deny"`)) {
				t.Errorf("a push: exit %d, want it refused with %q:\n%s", r.Code, sentence, said)
			}
			r = clitest.RunAtStdin(t, skein, folder, agent, tool, "hook", "claude", "PreToolUse")
			if said := r.Out(); r.Code != 0 || strings.Contains(said, "deny") {
				t.Errorf("a tool call: exit %d, want it through, answered alone:\n%s", r.Code, said)
			}

			if after := units(); !maps.Equal(before, after) {
				t.Errorf("the service manager's fakes changed, so a unit was loaded or started:\nbefore %v\nafter  %v", before, after)
			}
			if r := p.Stop(); r.Code != 0 || !strings.Contains(r.Stdout, "stopped") {
				t.Errorf("the Engine that ran before: code %d on its stop, want it still running and stopped by it:\n%s", r.Code, r.Out())
			}
		})
	}
}

// A person's skein engine restart ends a running skein-engine of another door
// number, the release before's after an upgrade or the one after's once skein
// goes back, and starts the one beside skein, which that skein's engine stop
// then ends; nothing but those two lines is typed.
//
// What it costs when this fails: an upgrade by our own notes leaves the old
// Engine running, and the line each refusal names is refused too, so every
// agent's guarded tool call is refused until a person ends the process.
func TestAPersonsRestartEndsAnEngineOfAnotherDoor(t *testing.T) {
	t.Parallel()
	next := strconv.Itoa(spec.DoorVersion + 1)
	for _, c := range []struct {
		name       string
		engineNext bool
	}{
		{"after an upgrade", false},
		{"after going back", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir, env := doorMachine(t)
			other, otherWorker := enginetest.Program, skeinProgram
			ours, oursEngine := skeinProgram.X(doorBuilt, next), enginetest.Program.X(doorBuilt, next)
			if c.engineNext {
				other, otherWorker, ours, oursEngine = oursEngine, ours, otherWorker, other
			}
			release, installed := isolate.TempDir(t), isolate.TempDir(t)
			engine := other.Install(t, release, "skein-engine")
			otherWorker.Install(t, release, "skein")
			enginetest.Database.Install(t, release, spec.DatabaseProgram)
			enginetest.Database.Install(t, installed, spec.DatabaseProgram)
			oursEngine.Install(t, installed, "skein-engine")
			skein := ours.Install(t, installed, "skein")

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			p, _ := engineAnswering(ctx, t, engine, dir, env, spec.ErrDoorMismatch)

			r := clitest.RunAt(t, skein, dir, env, "engine", "restart")
			stopsTheEngines(t, r.Out())
			if r.Code != 0 || !strings.Contains(r.Out(), "the Engine is up") {
				p.Stop()
				t.Fatalf("skein engine restart: exit %d, want the other release's Engine ended and this one's up:\n%s", r.Code, r.Out())
			}
			if was := p.Wait(); was.Code != 0 || !strings.Contains(was.Stdout, "stopped") {
				t.Errorf("the Engine that ran before: code %d, want a clean stop:\n%s", was.Code, was.Out())
			}
			if r := clitest.RunAt(t, skein, dir, env, "engine", "stop"); r.Code != 0 || !strings.Contains(r.Out(), "the Engine is stopped") {
				t.Errorf("skein engine stop after it: exit %d, want this release's own Engine stopped:\n%s", r.Code, r.Out())
			}
		})
	}
}
