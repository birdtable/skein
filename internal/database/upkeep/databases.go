//go:build cgo

package upkeep

import (
	"strings"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Databases is the care of the machine's database and each fleet's, their
// files in the folders of Dirs. Host is this machine's name on the ledger's
// chains, one of which takes a restore's line.
type Databases struct {
	Dirs paths.Dirs
	Host string
	// By is the program that restores, as a ledger line names it; "" is the
	// Engine.
	By string
}

// Size is the bytes the database name, "machine" or "fleet-<name>", takes on
// disk.
func (d Databases) Size(name string) (int64, error) {
	p, err := d.path(name)
	if err != nil {
		return 0, err
	}
	return store.FileSize(p)
}

// path is where the database named as Size names it sits.
func (d Databases) path(name string) (string, error) {
	if fleet, ok := strings.CutPrefix(name, "fleet-"); ok {
		return d.Dirs.FleetDatabase(fleet)
	}
	return d.Dirs.MachineDatabase()
}

// Files is the bytes of the database named as Size names it, its file and its
// write-ahead log apart.
func (d Databases) Files(name string) (file, wal int64, err error) {
	p, err := d.path(name)
	if err != nil {
		return 0, 0, err
	}
	return store.FileSizes(p)
}
