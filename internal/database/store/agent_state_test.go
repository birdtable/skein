//go:build cgo

package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An agent's state goes into the fleet's agent_state through its writer
// and is read back whole, its empty session and unset wake as NULL; a second
// put replaces the row; a sign of life moves seen_at forward and never back
// and touches nothing else; a sign of life for an agent with no row on that
// machine is spec.ErrNoAgentState; a row the record refuses is refused,
// whole; and another project's rows are not read.
//
// What it costs when this fails: the Host loses an agent's state on a
// second write, takes a late heartbeat for a newer one, or reads an agent
// alive on a machine that does not host it.
func TestTheHostsAgentStateRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, err := OpenFleetWriter(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC)
	hub := spec.AgentState{Project: "acme", Agent: "hub", Machine: "box", State: spec.AgentRunning,
		Session: "s-1", Launcher: "tmux", Since: at, Seen: at}
	builder := spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentParked,
		Launcher: "tmux", Since: at, Seen: at, Wake: at.Add(time.Hour)}
	for _, a := range []spec.AgentState{hub, builder, {Project: "tidy", Agent: "hub", Machine: "box",
		State: spec.AgentRunning, Launcher: "tmux", Since: at, Seen: at}} {
		if err := w.PutAgentState(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	got := states(t, w, "acme")
	if len(got) != 2 || !same(got[0], builder) || !same(got[1], hub) {
		t.Fatalf("acme's states read %+v, want builder-2 then hub as put", got)
	}

	hub.State, hub.Since, hub.Session = spec.AgentStopped, at.Add(time.Minute), ""
	if err := w.PutAgentState(ctx, hub); err != nil {
		t.Fatal(err)
	}
	if got := states(t, w, "acme"); len(got) != 2 || !same(got[1], hub) {
		t.Errorf("a second put of hub read %+v, want it replaced by %+v", got, hub)
	}

	if err := w.SeeAgent(ctx, "acme", "box", "builder-2", at.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := w.SeeAgent(ctx, "acme", "box", "builder-2", at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	builder.Seen = at.Add(5 * time.Minute)
	if got := states(t, w, "acme"); !same(got[0], builder) {
		t.Errorf("after two signs of life, the later first, builder-2 reads %+v, want %+v", got[0], builder)
	}
	for _, c := range []struct{ machine, agent string }{{"box", "nobody"}, {"other", "builder-2"}} {
		if err := w.SeeAgent(ctx, "acme", c.machine, c.agent, at); !errors.Is(err, spec.ErrNoAgentState) {
			t.Errorf("a sign of life of %s on %s: %v, want ErrNoAgentState", c.agent, c.machine, err)
		}
	}

	for _, bad := range []spec.AgentState{
		{Project: "acme", Agent: "x", Machine: "box", State: "flying", Launcher: "tmux", Since: at, Seen: at},
		{Project: "acme", Agent: "x", Machine: "box", State: spec.AgentRunning, Since: at, Seen: at},
		{Project: "acme", Agent: "x", Machine: "box", State: spec.AgentRunning, Launcher: "tmux", Seen: at},
	} {
		if err := w.PutAgentState(ctx, bad); err == nil {
			t.Errorf("the state %+v was taken", bad)
		}
	}
	if got := states(t, w, "acme"); len(got) != 2 {
		t.Errorf("refused rows left %d rows, want the 2 put", len(got))
	}
	if got := states(t, w, "tidy"); len(got) != 1 || got[0].Project != "tidy" {
		t.Errorf("tidy's states read %+v, want its one", got)
	}
}

func states(t *testing.T, w *Writer, project string) []spec.AgentState {
	t.Helper()
	got, err := w.AgentStates(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// same is whether a and b are one state, their times compared as instants.
func same(a, b spec.AgentState) bool {
	return a.Project == b.Project && a.Agent == b.Agent && a.Machine == b.Machine && a.State == b.State &&
		a.Session == b.Session && a.Launcher == b.Launcher && a.Since.Equal(b.Since) && a.Seen.Equal(b.Seen) &&
		a.Wake.Equal(b.Wake)
}
