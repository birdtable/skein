package cmd

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
	"github.com/birdtable/skein/internal/plan"
)

// What it costs when this fails: an agent the Engine holds no
// configuration for, or an older round's.
func TestTheWorkerSendsEachAgentsConfigurationAsGiven(t *testing.T) {
	t.Parallel()
	agent := func(name string) plan.Agent {
		return plan.Agent{Name: name, Effective: roster.Effective{Project: "acme", Agent: name, Runtime: "claude", Model: "opus"}}
	}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	c := &crew{
		Roster: &formation.Formation{Project: "acme", Cap: 3}, Tree: &roster.Tree{}, Now: func() time.Time { return at },
		Agents: []plan.Agent{agent("hub"), agent("builder-2"), {Name: "reviewer-1", Instance: true}},
	}
	copies := &fake.Given{}
	if err := sendGiven(context.Background(), c, lifecycle.NewRecorder(new(spec.Launchers)), copies); err != nil {
		t.Fatal(err)
	}
	got, err := copies.LastGiven(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, r := range got.Config {
		names[r.Agent] = r.Version != "" && r.At.Equal(at)
	}
	if len(got.Config) != 2 || !names["hub"] || !names["builder-2"] {
		t.Errorf("given %+v", got.Config)
	}
	if len(got.Limits) != 1 || got.Limits[0].Name != "cap" || got.Limits[0].Amount != 3 {
		t.Errorf("limits %+v", got.Limits)
	}
}

// countedGiven counts the sends it takes, and refuses while down is set.
type countedGiven struct {
	fake.Given
	sends int
	down  bool
}

func (g *countedGiven) PutGiven(ctx context.Context, project, machine string, given spec.Given) error {
	g.sends++
	if g.down {
		return errors.New("the Engine is down")
	}
	return g.Given.PutGiven(ctx, project, machine, given)
}

// A round that changed nothing sends the Engine no configuration. A changed
// one, a changed limit, a send that failed and an hour gone by each send.
//
// What it costs when this fails: every round writes every agent's whole
// config again, most of what a round of a fleet with long deny lists
// allocates; or the Engine keeps a configuration the roster no longer has.
func TestARoundThatChangedNothingSendsNoConfiguration(t *testing.T) { //nolint:paralleltest // it swaps EngineGiven, the process's own
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	hub := plan.Agent{Name: "hub", Effective: roster.Effective{Project: "acme", Agent: "hub", Runtime: "claude", Model: "opus", Deny: []string{"Bash(deploy *)"}}}
	c := &crew{
		Roster: &formation.Formation{Project: "acme", Cap: 3}, Tree: &roster.Tree{}, Now: func() time.Time { return at },
		Agents: []plan.Agent{hub},
	}
	copies := &countedGiven{}
	swap(t, &EngineGiven, func(string) spec.GivenCopies { return copies })
	give := givenAfter(t.Context(), lifecycle.NewRecorder(new(spec.Launchers)))
	for _, s := range []struct {
		name string
		do   func()
		want int // sends so far
	}{
		{"the first round", func() {}, 1},
		{"nothing changed, a minute on", func() { at = at.Add(time.Minute) }, 1},
		{"the same config, resolved again", func() {
			again := hub
			again.Effective.Deny = []string{"Bash(deploy *)"}
			c.Agents = []plan.Agent{again}
		}, 1},
		{"a rule more", func() {
			more := hub
			more.Effective.Deny = []string{"Bash(deploy *)", "Bash(ship *)"}
			c.Agents = []plan.Agent{more}
		}, 2},
		{"another cap", func() { c.Roster = &formation.Formation{Project: "acme", Cap: 4} }, 3},
		{"a change the Engine did not take", func() { copies.down, c.Agents = true, []plan.Agent{hub} }, 4},
		{"so it is sent again", func() { copies.down = false }, 5},
		{"and then no more", func() {}, 5},
		{"an hour on", func() { at = at.Add(givenAgain) }, 6},
	} {
		s.do()
		give(c)
		if copies.sends != s.want {
			t.Fatalf("%s: %d sends, want %d", s.name, copies.sends, s.want)
		}
	}
}
