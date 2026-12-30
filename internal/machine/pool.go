package machine

import (
	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobMachine is the build's spec.JobMachine: the OS reader's slots and its
// other readings that skein job asks for.
type jobMachine struct{ osmachine.JobPool }

// Disk is the OS reader's Disk.
func (jobMachine) Disk(state string) spec.DiskReading { return osmachine.Disk(state) }

// Memory is the OS reader's Memory.
func (jobMachine) Memory() spec.MemoryReading { return osmachine.Memory() }

// Program is Program.
func (jobMachine) Program(name string) (string, error) { return Program(name) }

// AppendLine is the OS reader's AppendLine.
func (jobMachine) AppendLine(path, line string) error { return osmachine.AppendLine(path, line) }
