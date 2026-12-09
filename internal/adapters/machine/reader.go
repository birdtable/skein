package machine

// The machine as the operating system says it: Info, Read, and the memory
// guard's reading of it (#868). machine.toml is
// internal/machine's, and internal/machine forwards these names to its
// readers.

import (
	"runtime"
	"time"

	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Info is the machine now. A figure the OS did not give is nil (R5).
type Info struct {
	RAM   int64
	Cores int
	Used  *int64
	Swap  *int64
	// Available is what a new process could have without the system
	// swapping: MemAvailable on Linux, and on macOS free, speculative,
	// purgeable and file-backed pages, an estimate C-52 checks against
	// Activity Monitor.
	Available *int64
	// Pressure is normal, elevated or high, "" when not read.
	Pressure string
	// Load is the one-minute load average, through go-proc, nil when not
	// read.
	Load *float64
	// Boot is when the machine last booted, nil when not read (R5): a
	// session whose last event is before it did not end by itself.
	Boot *time.Time
	// Disk is the free space of the volume skein's state folder is on,
	// where every agent's folder and scratch grow: the disk guard's
	// reading (#3475). Its Unread says why it is not read.
	Disk spec.DiskReading
	// WSL is whether the machine runs under WSL, from the kernel's version
	// line, Unread when that can't be read (wsl.go).
	WSL spec.Tri
	// Unread is what the OS did not say.
	Unread []string
}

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

// PressureNormal is the mildest pressure, in both vocabularies: Info's and
// machine.toml's [memory] pressure.
const PressureNormal = "normal"

// PressureElevated and PressureHigh are Info's two words above normal:
// machine.toml says warn and critical for the same levels.
const (
	PressureElevated = "elevated"
	PressureHigh     = "high"
)

// PressureLevel is a pressure word as a number, mildest 0, for comparing a
// reading with [memory] pressure: Info's words (normal, elevated, high) and
// the config's (normal, warn, critical) are the same three levels. -1 is a
// word that is neither.
func PressureLevel(s string) int {
	switch s {
	case PressureNormal:
		return 0
	case "warn", PressureElevated:
		return 1
	case "critical", PressureHigh:
		return 2
	}
	return -1
}

// Reading is what the memory guard reads of i.
func (i Info) Reading() spec.MemoryReading {
	return spec.MemoryReading{Available: i.Available, Swap: i.Swap, Pressure: Pressure(i.Pressure)}
}

// Pressure is a pressure word and its level, as the memory guard reads it.
func Pressure(s string) spec.Pressure { return spec.Pressure{Word: s, Level: PressureLevel(s)} }
