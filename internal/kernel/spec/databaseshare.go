package spec

import "errors"

// ErrDatabaseAtBound is a statement a database refused for want of memory:
// it is held to its share's memory, and the statement needed more. The
// refusal names the bound and the setting that raises it.
var ErrDatabaseAtBound = errors.New("the database is at its memory bound")

// DatabaseShare is one database's share of the machine, as DuckDB holds it
// to: the threads a statement runs on, and its memory_limit in bytes.
// DuckDB's own defaults are a thread per core and 80% of the memory for
// each database, and the Engine opens one a fleet and the machine's beside
// them, so each takes a share: machine.toml's [store] threads, memory and
// machine_memory, or the defaults below.
type DatabaseShare struct {
	Threads int
	Memory  int64
}

// The shares where machine.toml sets none, and the floors Fit grows from.
// One thread: a fleet's database answers the Engine's reads and its one writer, and a thread more is a
// core more in a burst; on a fleet of 220 MB, 40 agents over three weeks,
// one thread read the whole ledger and every event as fast as two. A
// fleet's bound is twice the most DuckDB held there, 46 MiB while a day's
// events went in, and every read and write took the same time under it as
// under 256 MiB, as under 64. The machine's is its bound before, which
// that fleet did not measure.
const (
	DefaultDatabaseThreads       = 1
	DefaultFleetDatabaseMemory   = 96 << 20
	DefaultMachineDatabaseMemory = 128 << 20
)

// MaxFittedDatabaseMemory is the most a database's unset share grows to with
// its file (Fit): a bound a person did not set never takes more than this of
// the machine. A machine file's memory or machine_memory sets any bound.
const MaxFittedDatabaseMemory = 1 << 30

// Fit is s for a database of size bytes on disk, where machine.toml sets no
// memory: twice the file, between s's memory, the floor, and
// MaxFittedDatabaseMemory. On a machine of four fleets whose files were 172
// to 267 MB, a fleet's database filled the fixed 96 MiB and a send could not
// wake its agent; 512M, about twice the largest file, ended it. A size of 0
// or less, a file not made yet or unread, is s.
func (s DatabaseShare) Fit(size int64) DatabaseShare {
	if size <= 0 {
		return s
	}
	s.Memory = max(s.Memory, min(2*size, MaxFittedDatabaseMemory))
	return s
}

// MinDatabaseMemory is the least bound machine.toml may give a database:
// the least that fleet's whole ledger was read under, where 32 MiB refused
// it.
const MinDatabaseMemory = 64 << 20

// FleetShare and MachineShare are the defaults' shares.
func FleetShare() DatabaseShare {
	return DatabaseShare{Threads: DefaultDatabaseThreads, Memory: DefaultFleetDatabaseMemory}
}

// MachineShare is the machine's database's share where machine.toml sets
// none.
func MachineShare() DatabaseShare {
	return DatabaseShare{Threads: DefaultDatabaseThreads, Memory: DefaultMachineDatabaseMemory}
}
