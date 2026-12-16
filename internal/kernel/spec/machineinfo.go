package spec

import "time"

// MachineInfo is the machine now, as the operating system says it: the
// machine reader (internal/adapters/machine) fills it, and the
// Orchestrator's packages are handed it, so they import no Host code. A
// figure the OS did not give is nil (R5).
type MachineInfo struct {
	RAM   int64
	Cores int
	Used  *int64
	Swap  *int64
	// Available is what a new process could have without the system
	// swapping: MemAvailable on Linux, and on macOS free, speculative,
	// purgeable and file-backed pages, an estimate C-52 checks against
	// Activity Monitor.
	Available *int64
	// Inactive is the pages on macOS's inactive queue, which Available
	// leaves out and the kernel takes back, by compressing the anonymous
	// ones, before it raises the pressure: nil where the system gives none,
	// as Linux and Windows count what they can take back in Available.
	Inactive *int64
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
	// reading. Its Unread says why it is not read.
	Disk DiskReading
	// WSL is whether the machine runs under WSL, from the kernel's version
	// line, Unread when that can't be read.
	WSL Tri
	// Unread is what the OS did not say.
	Unread []string
}

// PressureNormal is the mildest pressure, in both vocabularies:
// MachineInfo's and machine.toml's [memory] pressure.
const PressureNormal = "normal"

// PressureElevated and PressureHigh are MachineInfo's two words above
// normal: machine.toml says warn and critical for the same levels.
const (
	PressureElevated = "elevated"
	PressureHigh     = "high"
)

// PressureLevel is a pressure word as a number, mildest 0, for comparing a
// reading with [memory] pressure: MachineInfo's words (normal, elevated,
// high) and the config's (normal, warn, critical) are the same three
// levels. -1 is a word that is neither.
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

// PressureOf is a pressure word and its level, as the memory guard reads it.
func PressureOf(s string) Pressure { return Pressure{Word: s, Level: PressureLevel(s)} }

// Reading is what the memory guard reads of i.
func (i MachineInfo) Reading() MemoryReading {
	return MemoryReading{Available: i.Available, Inactive: i.Inactive, Swap: i.Swap, Pressure: PressureOf(i.Pressure)}
}
