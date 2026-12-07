package read_test

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/factfeed"
	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// downRows is skein-engine down: every call is ErrEngineDown.
type downRows struct{}

func (downRows) FactsHeld(context.Context, string, fact.FileID, spec.FactRead) (fact.Held, bool, error) {
	return fact.Held{}, false, spec.ErrEngineDown
}

func (downRows) PutFacts(context.Context, string, []spec.FactNote, []spec.FactSweep) (spec.FactRound, error) {
	return spec.FactRound{}, spec.ErrEngineDown
}

// With skein-engine down the view's store holds nothing, so each
// transcript is read from its start, as the view read it with no store.
//
// What it costs when this fails: a machine whose engine is down, or that
// runs none, shows no agent's context, turn or model.
func TestADownEngineHoldsNothingAndTheTranscriptIsReadWhole(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	cfg.Owners = read.NewSessionOwners()
	f := factfeed.New(t.Context(), factfeed.Options{Rows: downRows{}, Fleets: func() []string { return []string{"acme"} },
		Resolve: cfg.Owners.Resolve, Machine: "box", Warn: func(error) {}})
	t.Cleanup(func() { _ = f.Close(context.Background()) }) // the engine is down: the close's put fails, as the test means
	cfg.Store, cfg.Sweep, cfg.ReadBudget = f, f.Sweep, 20*time.Second
	r := read.New(cfg)
	defer r.Close()
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if hub := agents(t, s)["hub"]; hub.Context == nil || hub.Context.Used == nil {
		t.Errorf("hub's context with the engine down is unread: %+v; unread %+v", hub.Context, s.Unread)
	}
}
