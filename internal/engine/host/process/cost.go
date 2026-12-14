package process

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ownCost is what this process has spent since it started, its CPU time
// read by cpu: nil, or a read that fails, leaves it unread, with why.
// DuckDB's work is in its CPU time and its calls into C.
func ownCost(cpu func() (time.Duration, error)) spec.EngineCost {
	s := runcost.Read(cpu)
	out := spec.EngineCost{AllocBytes: s.AllocBytes, GCCPUMS: ms(s.GCCPU), CgoCalls: s.CgoCalls}
	if s.CPUErr != nil {
		out.Unread = append(out.Unread, "cpu: "+s.CPUErr.Error())
		return out
	}
	c := ms(s.CPU)
	out.CPUMS = &c
	return out
}

// ms is d in milliseconds.
func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
