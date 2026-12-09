package machine

// The machine as the operating system says it: Info, Read, and the memory
// guard's reading of it (#868). machine.toml is
// internal/machine's, and internal/machine forwards these names to its
// readers.

import (
	"runtime"

	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Info is the machine now: spec.MachineInfo, under the name this package
// has always given it.
type Info = spec.MachineInfo

// Read is the machine now, its disk read at skein's state folder state.
func Read(state string) Info {
	i := Info{Cores: runtime.NumCPU()}
	readMemory(&i)
	if r, err := load.Read(); err == nil {
		i.Load = &r.One
	}
	i.Disk = stateDisk(state)
	readWSL(&i)
	return i
}

// The pressure words are spec's, under the names this package has always
// given them.
const (
	PressureNormal   = spec.PressureNormal
	PressureElevated = spec.PressureElevated
	PressureHigh     = spec.PressureHigh
)

// PressureLevel is spec.PressureLevel.
func PressureLevel(s string) int { return spec.PressureLevel(s) }

// Pressure is a pressure word and its level, as the memory guard reads it.
func Pressure(s string) spec.Pressure { return spec.PressureOf(s) }
