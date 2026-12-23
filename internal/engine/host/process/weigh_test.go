package process

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet owned while the Engine runs, or one set up and not owned whose
// ledger it opens, has its agents' folders weighed at once, not at the
// next of the ten-minute weighs: status reads the weight.
//
// What it costs when this fails: for ten minutes after a fleet is set up or
// handed to the Engine, status says its agents' folders were not read.
func TestAFleetOwnedLaterIsWeighedAtOnce(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f := NewFleets(time.Now)
	f.open = func(name string) (FleetDatabase, error) { return dbs.Fleet(t.Context(), name) }
	f.has = func(string) (bool, error) { return true, nil }
	weighed := make(chan string, 4)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.weighing(ctx, Config{Weigh: func(_ context.Context, fleet string) error { weighed <- fleet; return nil }})
	}()
	defer func() { cancel(); <-done }()
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	waitWeighed(t, weighed, "acme")
	if _, err := f.Ledger(context.Background(), "tidy", false); err != nil {
		t.Fatal(err)
	}
	waitWeighed(t, weighed, "tidy")
}

// waitWeighed waits for fleet's weigh on weighed.
func waitWeighed(t *testing.T, weighed <-chan string, fleet string) {
	t.Helper()
	select {
	case got := <-weighed:
		if got != fleet {
			t.Errorf("weighed %s, want %s", got, fleet)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%s's database was opened after the Engine started, and it was not weighed within 10s", fleet)
	}
}
