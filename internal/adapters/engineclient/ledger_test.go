package engineclient

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A line sent to the socket reaches the fleet's rows. A fleet's ledger comes from the engine's socket whole, one machine's
// where one is named; an answer cut short is an error, a fleet not owned is
// the engine's refusal, and no engine is ErrEngineDown.
//
// What it costs when this fails: skein fleet history --check checks a chain cut short as
// whole, or says nothing of an engine that is not there.
func TestTheClientReadsAFleetsLedger(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{ledger: []string{"box 1", "box 2", "box-2 1"}}
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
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

	c := AtSocket(state)
	for machine, want := range map[string]string{"": "box 1\nbox 2\nbox-2 1\n", "box": "box 1\nbox 2\n"} {
		var got bytes.Buffer
		if err := c.Ledger(t.Context(), "acme", machine, &got); err != nil || got.String() != want {
			t.Errorf("Ledger of machine %q: %q (%v), want %q", machine, got.String(), err, want)
		}
	}
	if err := c.Ledger(t.Context(), "tidy", "", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("Ledger of a fleet not owned: %v, want the engine's refusal", err)
	}
	if err := c.RecordLine(t.Context(), "acme", []byte(`{"action":"started"}`)); err != nil || len(k.recorded) != 1 || k.recorded[0] != `acme {"action":"started"}` {
		t.Errorf("RecordLine: %v, the engine was sent %q", err, k.recorded)
	}
	if err := c.RecordLine(t.Context(), "tidy", []byte(`{}`)); !errors.Is(err, spec.ErrEngineNotOwned) {
		t.Errorf("RecordLine for a fleet not owned: %v, want ErrEngineNotOwned", err)
	}
	if err := AtSocket(testkit.ShortDir(t)).RecordLine(t.Context(), "acme", []byte(`{}`)); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("RecordLine with no engine: %v, want ErrEngineDown", err)
	}
	k.cut = errors.New("the database is gone")
	if err := c.Ledger(t.Context(), "acme", "", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "ended before its chain did") {
		t.Errorf("Ledger cut short: %v, want it said", err)
	}
	if err := AtSocket(testkit.ShortDir(t)).Ledger(t.Context(), "acme", "", &bytes.Buffer{}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("Ledger with no engine: %v, want ErrEngineDown", err)
	}
}
