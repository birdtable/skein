package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/machine"
)

// check reads the keeping rule back: the defaults as their days and MiB,
// and a limit set to 0 or "unlimited" as unlimited.
//
// What it costs when this fails: a person who set a limit off can't see
// that skein read it so, or reads 0 MiB as a limit of nothing.
func TestCheckSaysEachLimitAndUnlimitedForNone(t *testing.T) {
	t.Parallel()
	if got := storeLine(machine.Config{}); !strings.Contains(got, "up to 256 MiB") || !strings.Contains(got, "up to 512 MiB") {
		t.Errorf("defaults: %q, want 256 MiB a fleet and 512 MiB the machine", got)
	}
	zero := 0
	mc := machine.Config{Store: machine.Store{KeepDays: &zero, EdgeOKDays: &zero, EdgeFailedDays: &zero, MaxSize: "0", MachineMaxSize: machine.Unlimited}}
	if got := storeLine(mc); strings.Count(got, "unlimited") != 5 {
		t.Errorf("every limit off: %q, want unlimited five times", got)
	}
}
