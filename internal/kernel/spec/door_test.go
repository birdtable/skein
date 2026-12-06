package spec

import (
	"context"
	"testing"
	"time"
)

// fakeRemote is a remote adapter's stand-in: it holds one session and
// satisfies Door. Renaming a method here, or in Door, fails the build.
type fakeRemote struct {
	launched Command
	events   []Event
}

func (f *fakeRemote) Launch(_ context.Context, cmd Command) (string, error) {
	f.launched = cmd
	return "box:acme:builder-2", nil
}

func (f *fakeRemote) State(_ context.Context, handle string) (Observation, error) {
	return Observation{Handle: handle, State: "idle", At: time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC), Confidence: Reported}, nil
}

func (f *fakeRemote) Events(_ context.Context, _, cursor string) ([]Event, string, error) {
	if cursor != "" {
		return nil, cursor, nil
	}
	return f.events, "1", nil
}

var _ Door = (*fakeRemote)(nil)

// A fake remote adapter satisfies Door, and the three calls carry a
// session from launch to its events.
func TestDoorIsSatisfied(t *testing.T) {
	at := time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC)
	var d Door = &fakeRemote{events: []Event{{Kind: "stop", Session: "s1", At: at}}}
	ctx := context.Background()

	h, err := d.Launch(ctx, Command{Argv: []string{"claude"}, Name: "builder-2"})
	if err != nil || h == "" {
		t.Fatalf("Launch = %q, %v", h, err)
	}
	if o, err := d.State(ctx, h); err != nil || o.Handle != h || !o.Read() {
		t.Fatalf("State = %+v, %v", o, err)
	}
	evs, next, err := d.Events(ctx, h, "")
	if err != nil || len(evs) != 1 || next == "" {
		t.Fatalf("Events = %v, %q, %v", evs, next, err)
	}
	if evs, _, _ := d.Events(ctx, h, next); len(evs) != 0 {
		t.Fatalf("Events after the cursor = %v, want none", evs)
	}
}
