package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Status says in one line that the Engine does not keep the fleet, while an
// agent runs or is queued: how to hand it over, or, for one on the list the
// Engine can't own, why. With nothing up, and once the fleet is kept, it
// says nothing.
//
// What it costs when this fails: a fleet nothing restarts looks like any
// other (B-727), or status nags about a fleet that is not running.
func TestStatusSaysAFleetIsNotKept(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor
	p := newProject(t, logNowRoster)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	door := &fakeDoor{upAt: 1}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	says := func(state string) string {
		t.Helper()
		r := StatusReport{Agents: []AgentStatus{{Name: "builder", State: state}}}
		statusRead{dirs: envDirs(t)}.markEngine(t.Context(), fl.Roster, func(bool) string { return "" }, &r)
		return r.NotKept
	}
	for _, up := range []string{"idle", "queued"} {
		if got := says(up); !strings.Contains(got, "isn't keeping acme") || !strings.Contains(got, "skein fleet start --apply --watch") {
			t.Errorf("with an agent %s status says %q", up, got)
		}
	}
	if got := says("done"); got != "" {
		t.Errorf("with nothing up status says %q", got)
	}
	door.refused = map[string]string{"acme": "the disk is away"}
	if got := says("idle"); !strings.Contains(got, "can't keep acme") || !strings.Contains(got, "the disk is away") {
		t.Errorf("a fleet the Engine can't own: status says %q", got)
	}
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	if got := says("idle"); got != "" {
		t.Errorf("a kept fleet: status says %q", got)
	}
}

// noCommands is an Engine with nothing for the worker, which never says it
// keeps the fleet.
type noCommands struct{}

func (noCommands) Pending(ctx context.Context, _ string, _ bool, _ time.Duration) (spec.EngineCommand, bool, error) {
	<-ctx.Done()
	return spec.EngineCommand{}, false, nil
}
func (noCommands) Done(context.Context, spec.EngineApplied) error            { return nil }
func (noCommands) Landed(context.Context, string, []spec.EngineAction) error { return nil }

// saysPut is a run repo that says on put that it took a write.
type saysPut struct {
	*runlog.FakeForge
	put chan struct{}
}

func (f saysPut) PutRunLog(ctx context.Context, p spec.RunLogPut) (string, error) {
	commit, err := f.FakeForge.PutRunLog(ctx, p)
	f.put <- struct{}{}
	return commit, err
}

// A worker of a fleet the Engine does not keep writes the lines held before
// it started, with no command asking.
//
// What it costs when this fails: a line that said held waits for the next
// one, which may never come (B-727).
func TestAWorkerOfAnUnkeptFleetWritesTheHeldLines(t *testing.T) {
	p := newProject(t, logNowRoster)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	if _, err := nowline.Hold(nowRuns(fl, "acme/hq", "docs/runs"), nowline.Ask{Who: "builder", Text: "picked up", At: at}, "no worker"); err != nil {
		t.Fatal(err)
	}
	f := saysPut{FakeForge: &runlog.FakeForge{}, put: make(chan struct{}, 1)}
	swap(t, &logNowForge, func() spec.Forge { return f })
	swap(t, &EngineCommands, func(string) spec.EngineCommands { return noCommands{} })
	t.Setenv(engineFleetVar, "acme")
	ctx, end := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		withCommands(ctx, fl, p.file, &engine.Rounds{}, func(context.Context) int { t.Error("a round ran"); return 0 })
	}()
	select {
	case <-f.put:
	case <-time.After(10 * time.Second):
		t.Error("nothing was written")
	}
	end()
	<-done
	if got := f.Text("docs/runs/2026-12-09.md"); got != "NOW (builder): 03:07Z picked up\n" {
		t.Errorf("the log reads %q, want the held line", got)
	}
}
