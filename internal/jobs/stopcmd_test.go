//go:build unix

package jobs

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// skein job stop below the surface. An agent's stop of a
// neighbour's run is refused, naming whose it is, and the run goes on; a
// person's stop plans first, naming the run and stopping nothing, and with
// apply ends its tree; an agent stops its own at
// once. A session id, a job machine.toml does not name, and a machine with
// no job are refused.
//
// What it costs when this fails: an agent ends a neighbour's gate, or a
// person's stop runs without its plan.
func TestStopRunsAnAgentsOwnAndAPersonsAnyAfterThePlan(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("reads /proc")
	}
	dirs := paths.Dirs{State: t.TempDir()}
	ctx := context.Background()
	all := map[string]roster.Job{"heavy-test": {Slots: 1}}
	dir, err := Dir(dirs, "heavy-test")
	if err != nil {
		t.Fatal(err)
	}
	cmd := marked()
	run := startHelper(t, "hold", dir, "builder-3", cmd)

	lines, err := stopRuns(ctx, dirs, all, "heavy-test", Owner{Project: "acme", Agent: "builder-2"}, false)
	if len(lines) != 0 || !errors.Is(err, ErrNotYours) || !strings.Contains(err.Error(), "acme/builder-3") {
		t.Errorf("a neighbour's run: %v %v", lines, err)
	}
	lines, err = stopRuns(ctx, dirs, all, "", Owner{}, false)
	if err != nil || len(lines) != 1 || !strings.HasPrefix(lines[0], "would stop heavy-test slot 0: acme/builder-3's "+cmd) {
		t.Errorf("a person's plan: %v %v", lines, err)
	}
	// Nothing may end it: the run is watched for 100ms, as long as a
	// terminate the plan or the refusal had sent takes to land.
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for watched := time.After(100 * time.Millisecond); ; {
		if !running(run) {
			t.Fatal("the plan, or the neighbour's refusal, ended the run")
		}
		select {
		case <-tick.C:
			continue
		case <-watched:
		}
		break
	}
	lines, err = stopRuns(ctx, dirs, all, "heavy-test", Owner{}, true)
	if err != nil || len(lines) != 1 || !strings.HasPrefix(lines[0], "stopped heavy-test slot 0: acme/builder-3's") {
		t.Fatalf("a person's apply: %v %v", lines, err)
	}
	if err := run.Wait(); err != nil {
		t.Errorf("skein job did not end once its tree had: %v", err)
	}

	own := startHelper(t, "hold", dir, "builder-2", marked())
	if lines, err := stopRuns(ctx, dirs, all, "", Owner{Project: "acme", Agent: "builder-2"}, false); err != nil || len(lines) != 1 || !strings.HasPrefix(lines[0], "would stop heavy-test slot 0: acme/builder-2's") || !running(own) {
		t.Errorf("an agent's dry run: %v %v, its run goes on %t", lines, err, running(own))
	}
	if lines, err := stopRuns(ctx, dirs, all, "", Owner{Project: "acme", Agent: "builder-2"}, true); err != nil || len(lines) != 1 || !strings.HasPrefix(lines[0], "stopped heavy-test slot 0: acme/builder-2's") {
		t.Errorf("an agent's own: %v %v", lines, err)
	}
	_ = own.Wait()

	for name, want := range map[string]error{"11111111-2222-4333-8444-555555555555": ErrSessionID, "light": ErrNoJob} {
		if _, err := stopRuns(ctx, dirs, all, name, Owner{}, true); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	if _, err := stopRuns(ctx, dirs, nil, "", Owner{}, true); !errors.Is(err, ErrNoRun) {
		t.Errorf("no job at all: %v", err)
	}
	if who := Caller(func(k string) string {
		return map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"}[k]
	}); who != (Owner{Project: "acme", Agent: "builder-2"}) {
		t.Errorf("an agent's session: %+v", who)
	}
}
