package edges

import (
	"context"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapFactRows returns a spec.FactRows that calls rows through r, one edge
// event per request, its target the fleet, and l, the engine door's row,
// registered in Linked; it is an error only where Register refuses l. It
// holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapFactRows(rows spec.FactRows, r *Recorder, l Link) (spec.FactRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return factRowsEdge{rows: rows, r: r, adapter: l.Adapter}, nil
}

type factRowsEdge struct {
	rows    spec.FactRows
	r       *Recorder
	adapter string
}

// FactsHeld is spec.FactRows' FactsHeld, recorded.
func (w factRowsEdge) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	var held transcriptfact.Held
	var ok bool
	err := w.r.CallContext(ctx, w.adapter, "facts-held", project, func() (Sent, error) {
		var err error
		held, ok, err = w.rows.FactsHeld(ctx, project, id, read)
		return Sent{}, err
	})
	return held, ok, err
}

// PutFacts is spec.FactRows' PutFacts, recorded.
func (w factRowsEdge) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	var round spec.FactRound
	err := w.r.CallContext(ctx, w.adapter, "facts-put", project, func() (Sent, error) {
		var err error
		round, err = w.rows.PutFacts(ctx, project, notes, sweeps)
		return Sent{}, err
	})
	return round, err
}
