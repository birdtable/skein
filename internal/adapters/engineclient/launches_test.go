package engineclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/launchfake"
)

// A launch and an instance go to the engine whole and read back as they
// went, an agent or a name with no row none; a row the record refuses is
// ErrRefusedRow, and a socket nothing listens on ErrEngineDown.
//
// What it costs when this fails: a start resumes another session than the
// one it launched, or takes an Engine that is down for one with nothing to
// resume, and mints a session where it should have refused.
func TestTheClientKeepsWhatAStartLaunched(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{rows: map[string]spec.AgentState{}, Launches: &launchfake.Launches{}}
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	c := AtSocket(state)
	at := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	l := spec.Launch{Project: "acme", Agent: "builder-2", Session: "s-1", At: at}
	if err := c.PutLaunch(t.Context(), l); err != nil {
		t.Fatalf("PutLaunch: %v", err)
	}
	if got, ok, err := c.Launch(t.Context(), "acme", "builder-2"); err != nil || !ok || got != l {
		t.Errorf("Launch: %+v %v %v, want %+v", got, ok, err, l)
	}
	if got, ok, err := c.Launch(t.Context(), "acme", "hub"); err != nil || ok {
		t.Errorf("hub's launch: %+v %v %v, want none", got, ok, err)
	}
	in := spec.Instance{Project: "acme", Name: "builder-1a2b", Kind: "builder", Parent: "hub", Team: "core", Task: "acme/app#7", At: at}
	if err := c.PutInstance(t.Context(), in); err != nil {
		t.Fatalf("PutInstance: %v", err)
	}
	if got, ok, err := c.Instance(t.Context(), "acme", in.Name); err != nil || !ok || got != in {
		t.Errorf("Instance: %+v %v %v, want %+v", got, ok, err, in)
	}
	if got, ok, err := c.Instance(t.Context(), "acme", "builder-ffff"); err != nil || ok {
		t.Errorf("an instance never run: %+v %v %v, want none", got, ok, err)
	}
	if err := c.PutLaunch(t.Context(), spec.Launch{Project: "acme", Agent: "hub", At: at}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a launch with no session: %v, want ErrRefusedRow", err)
	}

	gone := AtSocket(testkit.ShortDir(t))
	if err := gone.PutLaunch(t.Context(), l); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("PutLaunch with no engine: %v, want ErrEngineDown", err)
	}
	if _, _, err := gone.Launch(t.Context(), "acme", "builder-2"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("Launch with no engine: %v, want ErrEngineDown", err)
	}
}
