package plan

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
)

// What a stop holds down the plan leaves, crashed or not running,
// and a running one stays as it is; a release lets one go or all, and the
// table has none left with the last.
func TestTheStopsHoldAgentsDown(t *testing.T) {
	holds := HoldsIn(&holdfake.Holds{}, "acme")
	if h, err := holds.ReadStopped(); err != nil || len(h) != 0 {
		t.Fatalf("no holds: %v %v", h, err)
	}
	if err := holds.HoldStopped(t.Context(), []string{"hub", "builder-2"}, "stop --all", t0); err != nil {
		t.Fatal(err)
	}
	if err := holds.HoldStopped(t.Context(), []string{"shop-lead"}, "stop", t0); err != nil {
		t.Fatal(err)
	}
	h, err := holds.ReadStopped()
	if err != nil || len(h) != 3 || h["hub"].By != "stop --all" || h["shop-lead"].By != "stop" || !h["hub"].At.Equal(t0) {
		t.Fatalf("%+v %v", h, err)
	}

	hub, b2, lead := agent("hub", "lead", "", "", 0, 0), agent("builder-2", "builder", "", "", 0, 0), agent("shop-lead", "lead", "", "", 0, 0)
	hub.Stopped, b2.Stopped = "held down by skein fleet stop", "held down by skein fleet stop"
	agents := []Agent{hub, b2, lead}
	obs := map[string]Observed{"builder-2": {State: contract.StoppedUnexpectedly, Session: "s1", Conversation: spec.Yes}}
	p := Make(context.Background(), World{Project: "acme", Agents: agents, Observed: obs}, guards(9), t0)
	for _, a := range p.Actions {
		want := Leave
		if a.Agent == "shop-lead" {
			want = Start
		}
		if a.Do != want || (want == Leave && a.Reason != "held down by skein fleet stop") {
			t.Errorf("%s: %s %q", a.Agent, a.Do, a.Reason)
		}
	}

	if out, err := holds.ReleaseStopped(t.Context(), []string{"hub", "nobody"}); err != nil || !slices.Equal(out, []string{"hub"}) {
		t.Errorf("one: %v %v", out, err)
	}
	if out, err := holds.ReleaseStopped(t.Context(), nil); err != nil || !slices.Equal(out, []string{"builder-2", "shop-lead"}) {
		t.Errorf("all: %v %v", out, err)
	}
	if h, err := holds.ReadStopped(); err != nil || len(h) != 0 {
		t.Errorf("a hold outlived the release of every one: %v %v", h, err)
	}
	if out, err := holds.ReleaseStopped(t.Context(), nil); err != nil || out != nil {
		t.Errorf("nothing held: %v %v", out, err)
	}
	// holdfake.Wire, in another test, stays for the whole binary.
	t.Cleanup(spec.RegisterHolds(nil))
	if _, err := HoldsAt(t.TempDir(), "acme").ReadStopped(); !errors.Is(err, spec.ErrNotRegistered) {
		t.Errorf("holds no build wired: %v, want %v", err, spec.ErrNotRegistered)
	}
}

// An agent nobody asked for is left off by a hold a start of the fleet lifts,
// with every person's stop and no agent asleep or parked. Written over a
// person's stop, it leaves the stop.
//
// What it costs when this fails: the fleet's start leaves an agent down that no
// person stopped, or wakes one that is asleep.
func TestAFleetStartLiftsAnAgentNobodyAskedFor(t *testing.T) {
	t.Parallel()
	holds := HoldsIn(&holdfake.Holds{}, "acme")
	for _, err := range []error{
		holds.HoldStopped(t.Context(), []string{"hub"}, "stop", t0),
		holds.HoldAsleep(t.Context(), "builder-3", t0),
		holds.HoldParked(t.Context(), "builder-4", "operator", "", t0),
		holds.HoldNotAsked(t.Context(), []string{"hub", "builder-2"}, "start", t0),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if h, err := holds.ReadStopped(); err != nil || h["hub"].For == NotAsked || h["builder-2"].For != NotAsked {
		t.Fatalf("held %+v, %v, want hub's stop kept and builder-2 left off", h, err)
	}
	want := []string{"builder-2", "hub"}
	if can, err := holds.Liftable(nil); err != nil || !slices.Equal(can, want) {
		t.Errorf("Liftable = %v, %v, want %v", can, err, want)
	}
	if out, err := holds.ReleaseStopped(t.Context(), nil); err != nil || !slices.Equal(out, want) {
		t.Errorf("released %v, %v, want %v", out, err, want)
	}
	if h, err := holds.ReadStopped(); err != nil || len(h) != 2 {
		t.Errorf("held after the release: %+v, %v, want the asleep and the parked one", h, err)
	}
}

// A person's stop outranks a park and an idle stand-down. Written
// over it, either one keeps the stop, so a note never wakes what a person
// stopped; LetGo, which undoes a park or a stand-down and follows a wake,
// drops only an asleep or parked hold, never the stop.
//
// What it costs when this fails: a park during a stand-down turns skein agent stop
// --all's hold into a park, and the watch starts the agent again on its next
// held note, as it did.
func TestAPersonsStopOutranksAParkAndAStandDown(t *testing.T) {
	holds := HoldsIn(&holdfake.Holds{}, "acme")
	if err := holds.HoldStopped(t.Context(), []string{"hub", "builder-2"}, "stop --all", t0); err != nil {
		t.Fatal(err)
	}
	if err := holds.HoldParked(t.Context(), "hub", "operator", "", t0); err != nil {
		t.Fatal(err)
	}
	if err := holds.HoldAsleep(t.Context(), "builder-2", t0); err != nil {
		t.Fatal(err)
	}
	if err := holds.HoldParked(t.Context(), "shop-lead", "operator", "", t0); err != nil {
		t.Fatal(err)
	}
	h, err := holds.ReadStopped()
	if err != nil || h["hub"].Reason != "" || h["hub"].By != "stop --all" || h["builder-2"].Reason != "" || h["shop-lead"].Reason != Parked {
		t.Fatalf("holds: %+v %v", h, err)
	}

	for _, a := range []string{"hub", "builder-2", "shop-lead", "nobody"} {
		if err := holds.LetGo(t.Context(), a); err != nil {
			t.Fatalf("let %s go: %v", a, err)
		}
	}
	h, err = holds.ReadStopped()
	if err != nil || len(h) != 2 || h["hub"].By != "stop --all" || h["builder-2"].By != "stop --all" {
		t.Errorf("after LetGo: %+v %v", h, err)
	}
}
