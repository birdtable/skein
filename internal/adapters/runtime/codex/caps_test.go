package codex

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/runtimetest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Codex's declaration validates and keeps the shared contract suite: every
// capability is declared, guard-closed is off with G-293 as its reason (the
// hook fails open), and each off capability is refused with its reason.
//
// What it costs when this fails: plan and doctor read codex as holding a
// closed push gate it does not have, and a gate that cannot run lets a push
// through (R9).
func TestCaps(t *testing.T) {
	t.Parallel()
	d := Declared()
	if e := d[spec.CapGuardClosed]; e.State != spec.CapOff || !strings.Contains(e.Reason, "fails open") {
		t.Errorf("guard-closed is %s (%q), want off, saying the hook fails open", e.State, e.Reason)
	}
	fixtures := map[spec.Capability]runtimetest.Fixture{}
	for c := range d {
		fixtures[c] = func() error { return Refuse(c) }
	}
	if e := d[spec.CapStatus]; e.State != spec.CapOff || e.Rung != spec.RungNone {
		t.Errorf("status is %s at rung %q, want off at none: no fixture shows a rung", e.State, e.Rung)
	}
	runtimetest.Caps(t, runtimetest.CapsCase{Runtime: "codex", Declared: d, Fixtures: fixtures})
}
