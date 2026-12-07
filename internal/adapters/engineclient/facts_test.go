package engineclient

import (
	"errors"
	"testing"

	"github.com/birdtable/go-testkit"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The client over the socket keeps the facts' contract the fleet's
// database keeps, a fleet whose database keeps none is ErrNoFacts, and a
// socket nothing listens on is ErrEngineDown on each call.
//
// What it costs when this fails: the view's transcripts are read again from
// their start on every process, or a feeder takes a dead engine for an
// empty record.
func TestTheClientKeepsTheFactRowsContract(t *testing.T) {
	t.Parallel()
	kepttest.FactRows(t, func(t *testing.T) spec.FactRows {
		t.Helper()
		return keptClient(t)
	})
	down := AtSocket(testkit.ShortDir(t))
	id := transcriptfact.Named("", "/home/acme/.claude/projects/a/s.jsonl", 3, []byte("{}\n"))
	id.Machine = "box"
	bare := keptClient(t)
	_, _, held := bare.FactsHeld(t.Context(), "bare", id, spec.FactRead{})
	_, put := bare.PutFacts(t.Context(), "bare", nil, nil)
	for call, err := range map[string]error{"FactsHeld": held, "PutFacts": put} {
		if !errors.Is(err, spec.ErrNoFacts) {
			t.Errorf("%s of a fleet that keeps no facts: %v, want ErrNoFacts", call, err)
		}
	}
	_, _, held = down.FactsHeld(t.Context(), "acme", id, spec.FactRead{})
	_, put = down.PutFacts(t.Context(), "acme", nil, nil)
	for call, err := range map[string]error{"FactsHeld": held, "PutFacts": put} {
		if !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%s with nothing listening: %v, want ErrEngineDown", call, err)
		}
	}
}
