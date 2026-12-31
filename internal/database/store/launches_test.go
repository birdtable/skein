//go:build cgo

package store

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet keeps the session each agent's start last launched and the
// instances its runs made: each read back whole, a later put in place of
// the earlier, an agent or a name with no row none, and a row missing what
// it names refused, leaving nothing written.
//
// What it costs when this fails: a start resumes another session than the
// one it launched, or none, and the agent's conversation is lost; or an
// instance counts against no team's share.
func TestAFleetKeepsWhatItsStartsLaunched(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	first := spec.Launch{Project: "acme", Agent: "builder-2", Session: "s-1", At: at}
	later := first
	later.Session, later.At = "s-2", at.Add(time.Minute)
	for _, l := range []spec.Launch{first, later} {
		if err := w.PutLaunch(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	if got, ok, err := w.Launch(ctx, "acme", "builder-2"); err != nil || !ok || got != later {
		t.Errorf("builder-2's launch is %+v %v %v, want the later %+v", got, ok, err, later)
	}
	if got, ok, err := w.Launch(ctx, "acme", "hub"); err != nil || ok {
		t.Errorf("hub, never launched, has %+v %v %v, want none", got, ok, err)
	}
	if err := w.PutLaunch(ctx, spec.Launch{Project: "acme", Agent: "hub", At: at}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a launch with no session: %v, want refused", err)
	}

	in := spec.Instance{Project: "acme", Name: "builder-1a2b", Kind: "builder", Parent: "hub", Team: "core", Task: "acme/app#7", At: at}
	if err := w.PutInstance(ctx, in); err != nil {
		t.Fatal(err)
	}
	bare := spec.Instance{Project: "acme", Name: "builder-3c4d", Kind: "builder", At: at}
	if err := w.PutInstance(ctx, bare); err != nil {
		t.Fatal(err)
	}
	for _, want := range []spec.Instance{in, bare} {
		if got, ok, err := w.Instance(ctx, "acme", want.Name); err != nil || !ok || got != want {
			t.Errorf("%s reads %+v %v %v, want %+v", want.Name, got, ok, err, want)
		}
	}
	if got, ok, err := w.Instance(ctx, "acme", "builder-ffff"); err != nil || ok {
		t.Errorf("an instance never run reads %+v %v %v, want none", got, ok, err)
	}
	if err := w.PutInstance(ctx, spec.Instance{Project: "acme", Name: "builder-5e6f", At: at}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("an instance of no kind: %v, want refused", err)
	}
}

// Every agent's last launch is one list, by agent, each the one Launch gives,
// and another fleet's are none of them.
//
// What it costs when this fails: a start resumes a session an agent left for
// a later one, or none.
func TestAFleetsLaunchesAreEachAgentsLast(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	for i, l := range []spec.Launch{
		{Agent: "hub", Session: "s-1"}, {Agent: "builder-2", Session: "s-2"}, {Agent: "hub", Session: "s-3"},
	} {
		l.Project, l.At = "acme", at.Add(time.Duration(i)*time.Minute)
		if err := w.PutLaunch(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	all, err := w.Launches(ctx, "acme")
	if err != nil || len(all) != 2 || all[0].Agent != "builder-2" || all[1].Agent != "hub" {
		t.Fatalf("the launches: %+v %v, want builder-2's and hub's", all, err)
	}
	for _, got := range all {
		if want, ok, err := w.Launch(ctx, "acme", got.Agent); err != nil || !ok || got != want {
			t.Errorf("%s's in the list %+v, alone %+v %v %v", got.Agent, got, want, ok, err)
		}
	}
	if other, err := w.Launches(ctx, "tidy"); err != nil || len(other) != 0 {
		t.Errorf("tidy's: %+v %v, want none", other, err)
	}
}
