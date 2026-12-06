package claude

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Claude's declaration names every capability with a state and a reason:
// the guard closed, the ask block, the idle wake, the stop block, waiting,
// the brief, the brief after a compaction and attach are on, and the
// account is off, since the runtime reads no account. Every capability of the older set
// is on in it.
//
// What it costs when this fails: plan and doctor read a capability Claude
// holds as missing and switch its feature off, or read the account as the
// runtime's and look for usage where there is none.
func TestCapsDeclared(t *testing.T) {
	t.Parallel()
	d := Declared()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []spec.Capability{
		spec.CapGuardClosed, spec.CapAskBlock, spec.CapWakeIdle, spec.CapStopBlock,
		spec.CapWaiting, spec.CapBrief, spec.CapBriefAfterCompact, spec.CapAttach,
	} {
		if d[c].State != spec.CapOn {
			t.Errorf("%s is %s, want on", c, d[c].State)
		}
	}
	if a := d[spec.CapAccount]; a.State != spec.CapOff || !strings.Contains(a.Reason, "reads no account") {
		t.Errorf("account is %s (%q), want off because the runtime reads no account", a.State, a.Reason)
	}
	for c, e := range d {
		if strings.TrimSpace(e.Reason) == "" {
			t.Errorf("%s is %s with no reason", c, e.State)
		}
	}
	for c, held := range (&Claude{}).Caps() {
		if held && d[c].State == spec.CapOff {
			t.Errorf("Caps holds %s, which the declaration has off", c)
		}
	}
}
