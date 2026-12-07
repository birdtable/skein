package agentstate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// rows is a Table in memory, as the fleet's writer keeps agent_state: a row
// per project and agent, a sign of life that never moves back.
type rows struct{ all []spec.AgentState }

func (r *rows) PutAgentState(_ context.Context, a spec.AgentState) error {
	r.all = slices.DeleteFunc(r.all, func(o spec.AgentState) bool { return o.Project == a.Project && o.Agent == a.Agent })
	r.all = append(r.all, a)
	slices.SortFunc(r.all, func(x, y spec.AgentState) int { return strings.Compare(x.Agent, y.Agent) })
	return nil
}

func (r *rows) SeeAgent(_ context.Context, project, machine, agent string, at time.Time) error {
	for i, a := range r.all {
		if a.Project == project && a.Agent == agent && a.Machine == machine {
			if at.After(a.Seen) {
				r.all[i].Seen = at
			}
			return nil
		}
	}
	return spec.ErrNoAgentState
}

func (r *rows) AgentStates(_ context.Context, project string) ([]spec.AgentState, error) {
	var out []spec.AgentState
	for _, a := range r.all {
		if a.Project == project {
			out = append(out, a)
		}
	}
	return out, nil
}

// A Keeper records an agent's start, its signs of life, a park that keeps
// its session and sets its wake, and a stop that clears both; it finds the
// running agents of its own machine that have gone quiet, and none of
// another machine's; and a change to an agent it has no row for on its
// machine is spec.ErrNoAgentState, writing nothing.
//
// What it costs when this fails: a parked agent's next start cannot resume
// its session, a stopped agent is woken, or the Host chases a quiet agent
// that another machine hosts.
func TestAKeeperRecordsWhatItsMachineDid(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC)
	table := &rows{}
	box := Keeper{Table: table, Project: "acme", Machine: "box"}
	other := Keeper{Table: table, Project: "acme", Machine: "other"}

	for _, s := range []struct {
		k     Keeper
		agent string
	}{{box, "hub"}, {box, "builder-2"}, {other, "e2e"}} {
		if err := s.k.Started(ctx, s.agent, "tmux", "s-"+s.agent, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := box.Seen(ctx, "hub", at.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	quiet, err := box.Quiet(ctx, at.Add(12*time.Minute), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(quiet) != 1 || quiet[0].Agent != "builder-2" {
		t.Errorf("box's quiet agents are %+v, want builder-2 alone (hub was seen, e2e is other's)", quiet)
	}

	wake := at.Add(time.Hour)
	if err := box.Parked(ctx, "builder-2", at.Add(13*time.Minute), wake); err != nil {
		t.Fatal(err)
	}
	b := get(t, table, "builder-2")
	if b.State != spec.AgentParked || b.Session != "s-builder-2" || !b.Wake.Equal(wake) || !b.Since.Equal(at.Add(13*time.Minute)) {
		t.Errorf("parked builder-2 reads %+v, want parked since 05:13 with its session and a wake at 06:00", b)
	}
	if quiet, _ := box.Quiet(ctx, at.Add(time.Hour), time.Minute); len(quiet) != 1 || quiet[0].Agent != "hub" {
		t.Errorf("after the park, box's quiet agents are %+v, want hub alone: a parked agent is not quiet", quiet)
	}
	if err := box.Stopped(ctx, "builder-2", at.Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if b := get(t, table, "builder-2"); b.State != spec.AgentStopped || b.Session != "" || !b.Wake.IsZero() {
		t.Errorf("stopped builder-2 reads %+v, want stopped with no session and no wake", b)
	}

	before := slices.Clone(table.all)
	for name, err := range map[string]error{
		"a park of e2e from box":   box.Parked(ctx, "e2e", at, time.Time{}),
		"a stop of nobody":         box.Stopped(ctx, "nobody", at),
		"a sign of life of nobody": box.Seen(ctx, "nobody", at),
	} {
		if !errors.Is(err, spec.ErrNoAgentState) {
			t.Errorf("%s: %v, want ErrNoAgentState", name, err)
		}
	}
	if !slices.Equal(before, table.all) {
		t.Errorf("a refused change wrote %+v", table.all)
	}
}

func get(t *testing.T, r *rows, agent string) spec.AgentState {
	t.Helper()
	for _, a := range r.all {
		if a.Agent == agent {
			return a
		}
	}
	t.Fatalf("no row for %s", agent)
	return spec.AgentState{}
}
