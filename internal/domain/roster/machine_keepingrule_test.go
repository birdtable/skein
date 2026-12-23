package roster

import (
	"strings"
	"testing"
)

// check reads the keeping rule back: the defaults as their days and MiB,
// and a limit set to 0 or "unlimited" as unlimited.
//
// What it costs when this fails: a person who set a limit off can't see
// that skein read it so, or reads 0 MiB as a limit of nothing.
func TestTheKeepingRuleSaysEachLimitAndUnlimitedForNone(t *testing.T) {
	t.Parallel()
	if got := (Machine{}).KeepingRule(); !strings.Contains(got, "up to 256 MiB") || !strings.Contains(got, "up to 512 MiB") {
		t.Errorf("defaults: %q, want 256 MiB a fleet and 512 MiB the machine", got)
	}
	zero := 0
	mc := Machine{Store: Store{KeepDays: &zero, EdgeOKDays: &zero, EdgeFailedDays: &zero, MaxSize: "0", MachineMaxSize: Unlimited}}
	if got := mc.KeepingRule(); strings.Count(got, "unlimited") != 5 {
		t.Errorf("every limit off: %q, want unlimited five times", got)
	}
}
