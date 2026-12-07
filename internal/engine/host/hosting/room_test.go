package hosting_test

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

func holdings(t *testing.T, room spec.MachineRoom) []string {
	t.Helper()
	held, err := room.RoomHeld(t.Context(), "box")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range held {
		out = append(out, h.Project+" "+h.Resource+" "+h.Holder+" "+h.Since.Format("15:04"))
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: two fleets' agents of one name overwrite
// each other's holding, or one fleet's stop releases the other's.
func TestTwoFleetsHoldRoomForAnAgentOfOneName(t *testing.T) {
	t.Parallel()
	room := &contract.Kept{}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	round := func(project, state string, at time.Time) {
		t.Helper()
		if err := hosting.Room(t.Context(), room, spec.RoomRound{Project: project, Machine: "box", At: at, Whole: true, Memory: 1,
			Roster: []string{"hub"}, Sights: []spec.AgentSight{{Agent: "hub", State: state}}}); err != nil {
			t.Fatal(err)
		}
	}
	round("acme", spec.AgentRunning, at)
	round("tidy", spec.AgentRunning, at)
	round("acme", spec.AgentRunning, at.Add(time.Hour))
	want := []string{"acme login acme/hub 12:00", "acme memory acme/hub 12:00", "tidy login tidy/hub 12:00", "tidy memory tidy/hub 12:00"}
	if got := holdings(t, room); !slices.Equal(got, want) {
		t.Fatalf("held %q, want %q", got, want)
	}
	round("acme", spec.AgentStopped, at.Add(2*time.Hour))
	if got := holdings(t, room); !slices.Equal(got, want[2:]) {
		t.Errorf("after acme's hub stopped, held %q, want %q", got, want[2:])
	}
}

// What it costs when this fails: a round that could not read an agent frees
// its room, and the machine takes one agent too many.
func TestAnUnreadAgentKeepsItsRoom(t *testing.T) {
	t.Parallel()
	room := &contract.Kept{}
	r := spec.RoomRound{Project: "acme", Machine: "box", At: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), Memory: 1,
		Roster: []string{"hub", "builder-2"}, Sights: []spec.AgentSight{{Agent: "hub", State: spec.AgentRunning}, {Agent: "builder-2", State: spec.AgentRunning}}}
	for _, next := range []struct {
		roster []string
		whole  bool
		want   int
	}{{r.Roster, false, 4}, {r.Roster, true, 4}, {[]string{"hub"}, false, 4}, {[]string{"hub"}, true, 2}} {
		if err := hosting.Room(t.Context(), room, r); err != nil {
			t.Fatal(err)
		}
		r.Roster, r.Whole, r.Sights = next.roster, next.whole, nil
		if err := hosting.Room(t.Context(), room, r); err != nil {
			t.Fatal(err)
		}
		if got := holdings(t, room); len(got) != next.want {
			t.Errorf("roster %q, whole %v: held %q, want %d", next.roster, next.whole, got, next.want)
		}
	}
}
