package guard

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// On macOS the memory guard reads the pressure first: with 0.1 GB free
// and 4 GB inactive, which macOS gives apart from what is available and
// takes back before its pressure rises, a start under normal pressure
// goes ahead past the 2G floor, saying so; under warn it is held, naming
// the floor, the pressure and the inactive pages. Where the system gives
// no inactive figure, as Linux's MemAvailable counts what it takes back,
// the floor holds under any pressure, as before, and so it does where
// the pressure was not read.
//
// What it costs when this fails: a start waits in R4's queue on memory
// ("118 MiB short of the 2G floor") while the Mac reads 46% free and its
// pressure normal, and the fleet stands still for no want of memory.
func TestTheMemoryGuardReadsThePressureFirst(t *testing.T) {
	t.Parallel()
	floor := (&roster.Memory{Available: "2G"}).Limits()
	const gb = int64(1) << 30
	read := func(avail int64, inactive *int64, pressure string) func() spec.MemoryReading {
		return func() spec.MemoryReading {
			return machine.Info{Available: &avail, Inactive: inactive, Pressure: pressure}.Reading()
		}
	}
	inactive := 4 * gb
	start := contract.Start{Kind: "builder", Fleet: fleet(0)}
	for _, c := range []struct {
		name     string
		read     func() spec.MemoryReading
		refused  bool
		want     []string
		wantNone string
	}{
		{"mac, normal", read(gb/10, &inactive, "normal"), false,
			[]string{"pressure is normal, so the 2G floor does not hold", "4.0 GiB inactive"}, ""},
		{"mac, warn", read(gb/10, &inactive, "warn"), true,
			[]string{"short of the 2G floor", "pressure is warn with 4.0 GiB inactive"}, ""},
		{"mac, pressure unread", read(gb/10, &inactive, ""), true,
			[]string{"short of the 2G floor"}, "pressure is"},
		{"linux, normal", read(gb/10, nil, "normal"), true,
			[]string{"short of the 2G floor"}, "pressure is"},
		{"mac, room", read(4*gb, &inactive, "warn"), false,
			[]string{"above the floor"}, ""},
	} {
		v := Memory{Limits: floor, Read: c.read}.Check(context.Background(), start)
		if v.Refused != c.refused {
			t.Errorf("%s: refused %v, want %v: %s", c.name, v.Refused, c.refused, v.Reason)
		}
		for _, w := range c.want {
			if !strings.Contains(v.Reason, w) {
				t.Errorf("%s: %q says no %q", c.name, v.Reason, w)
			}
		}
		if c.wantNone != "" && strings.Contains(v.Reason, c.wantNone) {
			t.Errorf("%s: %q says %q", c.name, v.Reason, c.wantNone)
		}
	}
}
