package marks

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// A stand-down is not asked, marked refused or cleared for a step that was
// left.
//
// What it costs when this fails: a round its fleet gave up on asks an agent
// to stand down, or clears the request the next round has just made.
func TestNoStandDownIsWrittenForAStepThatWasLeft(t *testing.T) {
	t.Parallel()
	d, now := paths.Dirs{State: isolate.TempDir(t)}, time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	left := leftstep.Context(t)
	if _, err := Ask(left, d, "acme", "builder", Request{Session: "s-1", By: "skein", Asked: now}); !errors.Is(err, step.ErrLeft) {
		t.Errorf("Ask for a step that was left: %v, want it refused", err)
	}
	if _, err := Read(d, "acme", "builder"); !errors.Is(err, ErrNone) {
		t.Errorf("the request after: %v, want none", err)
	}
	r, err := Ask(t.Context(), d, "acme", "builder", Request{Session: "s-1", By: "skein", Asked: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := Refused(left, d, "acme", "builder", r); !errors.Is(err, step.ErrLeft) || !RefusedAt(d, "acme", "builder", r).IsZero() {
		t.Errorf("Refused for a step that was left: %v, want no mark", err)
	}
	if err := Clear(left, d, "acme", "builder"); !errors.Is(err, step.ErrLeft) {
		t.Errorf("Clear for a step that was left: %v, want it refused", err)
	}
	if got, err := Read(d, "acme", "builder"); err != nil || got.Nonce != r.Nonce {
		t.Errorf("the request after a refused clear: %+v %v, want it kept", got, err)
	}
}
