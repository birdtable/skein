package lifecycle

// The disk guard among a start's checks, as a start asks it:
// machine.toml's [disk] floor over the free space of the volume skein's state folder is on, which the
// machine's reader takes and the caller hands in.

import (
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// DiskGuard is the disk guard's name and the guard, over limits, which is
// machine.toml's [disk] (nil for off), reading read, as a registry adds
// them.
func DiskGuard(limits *spec.DiskLimits, read func() spec.DiskReading) (string, contract.Guard) {
	return guard.NameDisk, guard.Disk{Limits: limits, Read: read}
}
