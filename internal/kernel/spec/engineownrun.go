package spec

import (
	"context"
	"time"
)

// The Engine's own run, from its socket: since when it has been running,
// who started it, and how long it was down before. A person asks to know
// whether the Engine will come back at login: an Engine started by hand
// will not.

// EngineOwnRunPath is the read's path.
const EngineOwnRunPath = "/engine-run"

// EngineGap is a time the Engine was down: from the last time the run
// before this one was known up to this run's start, nothing done in it was
// recorded.
type EngineGap struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// EngineOwnRun answers the read: StartedAt, when this run began, and
// StartedBy, EngineStartedByService or EngineStartedByHand. AtLogin is
// whether the login service brings it back after a login: false for a run
// started by hand. Gap is the downtime before this run, nil for the first
// start the machine's database holds and where the Engine opened none.
type EngineOwnRun struct {
	Contract  int        `json:"contract"`
	StartedAt time.Time  `json:"started_at"`
	StartedBy string     `json:"started_by"`
	AtLogin   bool       `json:"at_login"`
	Gap       *EngineGap `json:"gap,omitempty"`
	// Databases is each database the Engine holds open, the machine's first,
	// as it read them for this answer.
	Databases []EngineDatabase `json:"databases"`
	// GoMemory is the Engine's own Go memory as it read it for this answer:
	// what DuckDB holds is outside it.
	GoMemory EngineGoMemory `json:"go_memory"`
}

// EngineGoMemory is the Engine process's Go runtime memory: HeapInuse, the
// bytes in the heap's spans in use, and Sys, all the Go runtime took from
// the system. DuckDB's memory, allocated in C, is in neither.
type EngineGoMemory struct {
	HeapInuse int64 `json:"heap_inuse_bytes"`
	Sys       int64 `json:"sys_bytes"`
}

// EngineDatabase is one database the Engine holds open, read at the ask:
// what DuckDB holds of it in memory, by DuckDB's own tag, what it spilled to
// temporary files, and its file and its write-ahead log on disk. Name is
// "machine" or "fleet-<name>", as a backup names it. A value not read is
// nil, with why in Unread, never 0 (R5).
type EngineDatabase struct {
	Name        string      `json:"name"`
	Memory      []MemoryTag `json:"memory"`
	MemoryBytes *int64      `json:"memory_bytes"`
	TempFiles   *int        `json:"temp_files"`
	TempBytes   *int64      `json:"temp_bytes"`
	FileBytes   *int64      `json:"file_bytes"`
	WALBytes    *int64      `json:"wal_bytes"`
	Unread      []string    `json:"unread,omitempty"`
}

// MemoryTag is one of DuckDB's memory tags in a database (duckdb_memory()):
// the bytes it holds in memory and those it holds in temporary storage.
type MemoryTag struct {
	Tag       string `json:"tag"`
	Bytes     int64  `json:"bytes"`
	TempBytes int64  `json:"temp_bytes"`
}

// DatabaseMemory is a database's own reading of DuckDB's memory, each tag
// that holds any, and of its temporary files: how many and their bytes.
type DatabaseMemory struct {
	Tags      []MemoryTag
	TempFiles int
	TempBytes int64
}

// Total is the bytes m's tags hold in memory.
func (m DatabaseMemory) Total() int64 {
	var n int64
	for _, t := range m.Tags {
		n += t.Bytes
	}
	return n
}

// OwnRunRead is the Engine's read of its own run from the machine's
// database. A socket that does not answer is ErrEngineDown.
type OwnRunRead interface {
	OwnRun(ctx context.Context) (EngineOwnRun, error)
}
