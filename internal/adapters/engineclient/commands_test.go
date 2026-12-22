package engineclient

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// acmeKeeper owns the one fleet acme and holds no rows.
type acmeKeeper struct{ rowsKeeper }

func (*acmeKeeper) Owned() []spec.EngineFleet {
	return []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml"}}
}

// commandClient is a Client of a door that owns acme, until the test ends.
func commandClient(t *testing.T) Client {
	t.Helper()
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(state), &acmeKeeper{})
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	return AtSocket(state)
}

// A worker that takes its fleet not to be kept, where the engine owns it, is
// told at once that it is, and not at the end of the time it would wait.
//
// What it costs when this fails: a fleet's worker runs on as if nobody kept
// the fleet, for as long as no command comes.
func TestAWorkerIsToldAtOnceThatItsFleetIsKept(t *testing.T) {
	t.Parallel()
	c := commandClient(t)
	if m, ok, err := c.Pending(t.Context(), "acme", false, time.Minute); !ok || err != nil || m.ID != "" || m.Command != spec.EngineSaysKept {
		t.Fatalf("an owned fleet's worker that takes it not to be kept: %+v %v %v, want told at once", m, ok, err)
	}
}

// A command's Command reaches the worker of its fleet whole, its caller
// with it, and the command reads what the worker did, not done until the
// worker says; with no worker asking, or a fleet the engine does not own,
// the Command is spec.ErrEngineNoWorker, as is a machine Command that is not
// the stop, and a Command with no plan, refused in the engine's words: a
// refusal is a Command not taken.
//
// What it costs when this fails: a command that waits on a fleet nothing
// applies, or one that runs its own round over an apply the worker made.
func TestACommandReachesTheWorkerAndComesBackDone(t *testing.T) {
	t.Parallel()
	c := commandClient(t)
	ctx := t.Context()
	cmd := spec.EngineCommand{Fleet: "acme", Command: "start", Args: map[string]string{"agent": "hub"}, Plan: "d", Caller: "builder-2"}
	if _, err := c.Apply(ctx, cmd); !errors.Is(err, spec.ErrEngineNoWorker) {
		t.Fatalf("a Command before any worker asked: %v, want no worker", err)
	}
	if _, ok, err := c.Pending(ctx, "acme", true, 0); ok || err != nil {
		t.Fatalf("a worker's ask with none waiting: %v %v", ok, err)
	}
	for name, bad := range map[string]spec.EngineCommand{
		"not owned": {Fleet: "tidy", Command: "start", Plan: "d"},
		"machine":   {Command: "start", Plan: "d"},
	} {
		if _, err := c.Apply(ctx, bad); !errors.Is(err, spec.ErrEngineNoWorker) {
			t.Errorf("%s: %v, want no worker", name, err)
		}
	}
	if got, err := c.Fleets(ctx); err != nil || len(got.Fleets) != 1 || got.Fleets[0].Name != "acme" {
		t.Errorf("the fleets the engine owns: %+v %v, want acme", got, err)
	}
	if _, err := c.Apply(ctx, spec.EngineCommand{Fleet: "acme", Command: "start"}); !errors.Is(err, spec.ErrEngineNoWorker) || !strings.Contains(err.Error(), "digest of its plan") {
		t.Errorf("a Command with no plan: %v, want not taken, in the engine's words", err)
	}
	q, err := c.Apply(ctx, cmd)
	if err != nil || q.ID == "" {
		t.Fatalf("the Command: %+v %v", q, err)
	}
	got, ok, err := c.Pending(ctx, "acme", true, time.Second)
	if err != nil || !ok || got.ID != q.ID || got.Caller != "builder-2" || got.Args["agent"] != "hub" || got.Plan != "d" {
		t.Fatalf("the worker took %+v %v %v, want the Command, id %s", got, ok, err, q.ID)
	}
	if _, done, err := c.Applied(ctx, q.ID, 0); done || err != nil {
		t.Fatalf("a Command not done yet: %v %v", done, err)
	}
	did := spec.EngineApplied{ID: q.ID, Code: 5, Actions: []spec.EngineAction{{Action: "start hub", Outcome: spec.EngineActionRefused, Reason: "the cap"}}}
	if err := c.Done(ctx, did); err != nil {
		t.Fatal(err)
	}
	a, done, err := c.Applied(ctx, q.ID, time.Second)
	if err != nil || !done || a.Code != 5 || len(a.Actions) != 1 || a.Actions[0].Reason != "the cap" {
		t.Errorf("what was done: %+v %v %v", a, done, err)
	}
	if err := c.Done(ctx, did); err == nil {
		t.Error("a second answer for one Command was taken")
	}
}
