package cmd

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/plan"
)

// What it costs when this fails: the Engine's worker records nothing its
// agents take of the machine, or records it from a plan it did not apply.
func TestTheWorkersRoundSaysWhatItsAgentsHold(t *testing.T) { //nolint:paralleltest // serial: it sets the worker's wiring
	was, wasKeep := EngineRoom, Engine.Room
	t.Cleanup(func() { EngineRoom, Engine.Room = was, wasKeep })
	EngineRoom = func(string) spec.MachineRoom { return &contract.Kept{} }
	var rounds []spec.RoomRound
	Engine.Room = func(_ context.Context, _ spec.MachineRoom, r spec.RoomRound) error {
		rounds = append(rounds, r)
		return nil
	}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	c := &crew{Roster: &formation.Formation{Project: "acme"}, Tree: &config.Tree{}, Rows: &noRows{},
		Agents: []plan.Agent{{Name: "hub"}}, Now: func() time.Time { return at }}
	after := rowsAfter(t.Context(), &c)
	after("timer", plan.Plan{Project: "acme"}, errors.New("not applied"))
	after("timer", plan.Plan{Project: "acme"}, nil)
	if len(rounds) != 1 || rounds[0].Project != "acme" || rounds[0].Machine != "box" || !rounds[0].At.Equal(at) ||
		rounds[0].Memory != guard.DefaultPerStart || !slices.Equal(rounds[0].Roster, []string{"hub"}) {
		t.Errorf("the Host was handed %+v", rounds)
	}
}
