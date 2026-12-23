package cmd

import (
	"context"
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
