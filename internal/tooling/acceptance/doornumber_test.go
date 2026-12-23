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
			dir, env, run := unkeptFleetMachine(t)
			env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the socket's path is held to its length
			launchctl, systemctl := isolate.TempDir(t), isolate.TempDir(t)
			env["SKEIN_FAKE_LAUNCHCTL_DIR"], env["SKEIN_FAKE_SYSTEMCTL_DIR"] = launchctl, systemctl
			if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
				t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
			}
			folder := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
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
			workerBuild.Install(t, release, "skein")
			skein := skeinBuild.Install(t, isolate.TempDir(t), "skein")

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			p, _ := engineAnswering(ctx, t, engine, dir, env, spec.ErrDoorMismatch)
			sentence := reasons.DoorMismatch(strconv.Itoa(c.engine), strconv.Itoa(c.skein))
			if !strings.Contains(sentence, "skein-engine") || !strings.Contains(sentence, reasons.RestartEngine()) {
				t.Fatalf("the door's sentence names neither the Engine nor the line to type: %s", sentence)
			}

			r := clitest.RunAt(t, skein, dir, env, "engine", "start", "--dry-run")
			if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), sentence) {
				t.Errorf("skein engine start: exit %d, want %d with %q:\n%s", r.Code, ending.Code(ending.Failed), sentence, r.Out())
			}

			agent := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder", "CLAUDE_PID": ""} // builder's session, as skein starts it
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
