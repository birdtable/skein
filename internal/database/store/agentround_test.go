//go:build cgo

package store

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A round's rows are written in one call: a row whole, a sign of life moving
// only the seen time of a row held, and writing it whole where none is held.
// A row the record refuses is left out and said.
//
// What it costs when this fails: a round's write loses the agents' states, or
// one bad row holds back the rest.
func TestARoundIsWrittenInOneCall(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	if err := w.PutAgentState(ctx, ranAt("s1", at)); err != nil {
		t.Fatal(err)
	}
	sign := ranAt("s2", at.Add(time.Minute))
	other := ranAt("s3", at)
	other.Agent = "builder-2"
	bad := ranAt("s4", at)
	bad.Agent, bad.State = "builder-3", "nonsense"
	err := w.PutAgentRound(ctx, spec.AgentRound{Project: "acme", Machine: "box",
		Rows: []spec.AgentState{bad, other}, Seen: []spec.AgentState{sign}})
	if !errors.Is(err, spec.ErrRefusedRow) {
		t.Fatalf("a refused row is said as %v", err)
	}
	rows, err := w.AgentStates(ctx, "acme")
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %v, %v", rows, err)
	}
	if got := rows[0]; got.Session != "s1" || !got.Seen.Equal(sign.Seen) || !got.Since.Equal(at) {
		t.Errorf("after a sign of life: %+v", got)
	}
	if got := rows[1]; got.Agent != "builder-2" || got.Session != "s3" {
		t.Errorf("the row written whole: %+v", got)
	}
}
