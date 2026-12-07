package agentrows

import (
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Limits is the counts of agents a Host is given as of at: the fleet's cap
// as "cap", each kind's max as "max.<kind>", and machine.toml's cap as
// "machine_cap". One that is not set has no row.
func Limits(f *formation.Formation, machineCap *int, at time.Time) []spec.GivenLimit {
	out := []spec.GivenLimit{}
	add := func(name string, n int) {
		if n > 0 {
			out = append(out, spec.GivenLimit{Name: name, Amount: int64(n), At: at})
		}
	}
	add("cap", f.Cap)
	for _, k := range f.Kinds {
		add("max."+k.Name, k.Max)
	}
	// 0 is a cap too: nothing of any fleet runs here
	if machineCap != nil && *machineCap >= 0 {
		out = append(out, spec.GivenLimit{Name: "machine_cap", Amount: int64(*machineCap), At: at})
	}
	return out
}
