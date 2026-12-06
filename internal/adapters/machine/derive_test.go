package machine

import (
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The rule gives today's numbers on a 16 GB, 10-core Mac (up to 20
// agents over a 2 GB free floor), scales with the machine,
// keeps a tenth of a larger one free, and never derives a cap under 1. Each
// says the numbers it read.
//
// What it costs when this fails: a machine with no cap in machine.toml runs
// as many agents as are declared, or a big machine is held to a small one's.
func TestDeriveGivesACapAndAFloorFromTheMachine(t *testing.T) {
	for _, c := range []struct {
		name  string
		cores int
		total int64
		cap   int
		floor int64
	}{
		{"a 16 GB, 10-core Mac", 10, 16 << 30, 20, 2 << 30},
		{"a Linux box of 20 cores and 31 GB", 20, 32664032 << 10, 40, (32664032 << 10) / 10},
		{"memory holds it: 16 cores and 8 GB", 16, 8 << 30, 8, 2 << 30},
		{"a box with no room above the floor still runs one", 2, 2 << 30, 1, 2 << 30},
	} {
		d := derive(c.cores, c.total, nil, spec.DeriveRule{})
		if d.Unread != "" || d.Cap == nil || d.Floor == nil || *d.Cap != c.cap || *d.Floor != c.floor || d.Cores != c.cores || d.RAM != c.total {
			t.Errorf("%s: %+v", c.name, d)
			continue
		}
		if !strings.Contains(d.Why, "over "+strconv.Itoa(c.cores)+" cores") || !strings.Contains(d.Why, "cap "+strconv.Itoa(c.cap)) {
			t.Errorf("%s: the numbers it read: %q", c.name, d.Why)
		}
	}
}

// A machine whose cores or memory could not be read has no cap and no
// floor, and says why: never a 0 that reads as "none may run".
func TestDeriveOfAMachineNotReadIsUnreadNeverZero(t *testing.T) {
	for name, d := range map[string]struct {
		cores  int
		total  int64
		unread []string
	}{
		"no cores":        {0, 16 << 30, nil},
		"no memory":       {10, 0, nil},
		"a read failed":   {10, 16 << 30, []string{"hw.logicalcpu: operation not permitted"}},
		"a negative read": {-1, 16 << 30, nil},
	} {
		got := derive(d.cores, d.total, d.unread, spec.DeriveRule{})
		if got.Unread == "" || got.Cap != nil || got.Floor != nil || got.Why != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// This machine derives a cap and a floor, or says why it cannot.
func TestDeriveOnThisMachine(t *testing.T) {
	d := Derive(spec.DeriveRule{})
	if (d.Cap == nil) == (d.Unread == "") {
		t.Errorf("%+v", d)
	}
}

// A rule from machine.toml's [memory] changes what is derived, field by
// field, and a field left at 0 is the default: skein sets defaults, and the
// configuration overrides them.
func TestDeriveTakesItsNumbersFromTheRule(t *testing.T) {
	const total = int64(16) << 30
	base := derive(10, total, nil, spec.DeriveRule{})
	if *base.Cap != 20 || *base.Floor != 2<<30 {
		t.Fatalf("default: %+v", base)
	}
	for name, c := range map[string]struct {
		rule  spec.DeriveRule
		cap   int
		floor int64
	}{
		"agents per core":  {spec.DeriveRule{AgentsPerCore: 1}, 10, 2 << 30},
		"memory per agent": {spec.DeriveRule{PerAgent: 2 << 30}, 7, 2 << 30},
		"floor minimum":    {spec.DeriveRule{FloorMin: 4 << 30}, 17, 4 << 30},
		"floor fraction":   {spec.DeriveRule{FloorFraction: 0.5}, 11, 8 << 30},
	} {
		d := derive(10, total, nil, c.rule)
		if d.Cap == nil || *d.Cap != c.cap || *d.Floor != c.floor {
			t.Errorf("%s: %+v, want cap %d floor %d", name, d, c.cap, c.floor)
		}
	}
}
