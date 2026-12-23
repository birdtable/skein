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
	// NeededBy is what keeps the Engine up, as it last asked, and RestsAt
	// when it stops by itself if nothing comes, nil while something needs
	// it. Both are empty for a run that never stops by itself.
	NeededBy string     `json:"needed_by,omitempty"`
	RestsAt  *time.Time `json:"rests_at,omitempty"`
	// Databases is each database the Engine holds open, the machine's first,
	// as it read them for this answer.
	Databases []EngineDatabase `json:"databases"`
	// GoMemory is the Engine's own Go memory as it read it for this answer:
	// what DuckDB holds is outside it.
	GoMemory EngineGoMemory `json:"go_memory"`
	// Cost is what the Engine process has spent since it started, read for
	// this answer.
	Cost EngineCost `json:"cost"`
	// Processes is the Engine and each process it started, each with the
	// memory the system counts it (RSS, and the footprint D20 names), read
	// for this answer.
	Processes []EngineProcess `json:"processes"`
	// Routes is each door route's calls, by the asker that made them, over
	// the last minute and since the Engine started.
	Routes []EngineRoute `json:"routes"`
}

// EngineProcess is the Engine, or a process of its own, as the system sees
// it: RSS, which counts memory the allocator freed and the system has not
// taken back, and Footprint, the figure each system sums (go-proc's
// Footprint: physical footprint, PSS, private working set). GoHeapInuse
// and GoSys are the process's own Go runtime's, where it said them, and
// Rounds a worker's last rounds as it measured them, and Served the last
// commands it served. A value not read is
// nil, with why in Unread, never 0 (R5). A fleet's loop that runs inside the
// Engine is listed too (ProcessLoop): its PID is the Engine's, whose own entry
// holds the memory, and its rounds' CPU, allocations, asks and starts are the
// whole Engine's over each round, every fleet's and the door's among them.
type EngineProcess struct {
	Role string `json:"role"`
	PID  int    `json:"pid"`
	Name string `json:"name,omitempty"`
	// Fleet is the fleet a worker or a loop runs the rounds of, as a worker said with its
	// memory; empty for the Engine, its web and a worker that has said none.
	Fleet       string        `json:"fleet,omitempty"`
	RSS         *int64        `json:"rss_bytes"`
	Footprint   *int64        `json:"footprint_bytes"`
	GoHeapInuse *int64        `json:"go_heap_inuse_bytes"`
	GoSys       *int64        `json:"go_sys_bytes"`
	Rounds      []EngineRound `json:"rounds,omitempty"`
	// Served is the last commands the worker served, each measured as a
	// round is, Why its command's name.
	Served []EngineRound `json:"served,omitempty"`
	// Audit is what a worker's audits found that no event told, absent where
	// it makes none.
	Audit  *EngineAudit `json:"audit,omitempty"`
	Unread []string     `json:"unread,omitempty"`
}

// EngineAudit is a worker's audits since it started: how many it made and
// when the last, and the Misses they found, the events the Engine was never
// told of, in all and by the event's kind.
type EngineAudit struct {
	Audits  int            `json:"audits"`
	LastAt  *time.Time     `json:"last_at,omitempty"`
	Misses  int            `json:"misses"`
	ByEvent map[string]int `json:"by_event"`
}

// The roles of an EngineProcess.
const (
	ProcessEngine = "engine"
	ProcessChild  = "child"
	// ProcessLoop is a fleet's loop inside the Engine, no process of its own.
	ProcessLoop = "loop"
)

// EngineRoute is one door route's calls by one asker: Calls since the
// Engine started, CallsMinute in the last 60 seconds, and the time they took.
// Asker is the command that made them, as the client names it
// (EngineAskerHeader), "unnamed" where a call named none.
type EngineRoute struct {
	Route       string  `json:"route"`
	Asker       string  `json:"asker"`
	Calls       int     `json:"calls"`
	CallsMinute int     `json:"calls_minute"`
	MeanMS      float64 `json:"mean_ms"`
	MaxMS       float64 `json:"max_ms"`
	// P50MS and P99MS are the median and the 99th percentile of the
	// route's latest calls by the asker, at most the last 256: what a
	// tool call's answer is held to, read under load.
	P50MS float64 `json:"p50_ms"`
	P99MS float64 `json:"p99_ms"`
}

// EngineAskerHeader is the request header that names the command asking.
const EngineAskerHeader = "X-Skein-Asker"

// EngineOwnHeader is the request header of a call the Engine makes to its
// own door: a mark it made as it started, which no other process has.
const EngineOwnHeader = "X-Skein-Engine-Own"

// EngineWorkerMemoryPath is where a worker tells the Engine its own Go
// memory, a write.
const EngineWorkerMemoryPath = "/engine-worker-memory"

// EngineWorkerMemory is what a worker says of itself: its pid and its Go
// runtime's memory.
type EngineWorkerMemory struct {
	Contract int `json:"contract"`
	PID      int `json:"pid"`
	// Fleet is the fleet whose rounds the worker runs.
	Fleet       string `json:"fleet"`
	GoHeapInuse int64  `json:"go_heap_inuse_bytes"`
	GoSys       int64  `json:"go_sys_bytes"`
	// Rounds is the worker's last rounds, oldest first, each as it measured
	// it: they ride on the memory it tells, so no other call carries them.
	Rounds []EngineRound `json:"rounds"`
	// Served is the last commands it served, oldest first, each measured as
	// a round is, Why its command's name: absent from a worker that serves
	// none, and from one of a release before.
	Served []EngineRound `json:"served,omitempty"`
	// Audit is what its audits found, absent from a worker that makes none.
	Audit *EngineAudit `json:"audit,omitempty"`
}

// EngineRound is one round of a worker, as the worker measured it from its
// start to its rows sent: when it ended and why it ran, its wall time, the
// process's CPU time over it (nil where unread, with why in Unread, never
// 0), what the heap was given, the collector's CPU as the Go runtime
// estimates it, each step's wall time, and what it asked of the ledger. The
// CPU, the allocations and the asks are the process's, so a Command the
// worker served in the round counts in it.
type EngineRound struct {
	At          time.Time         `json:"at"`
	Why         string            `json:"why"`
	WallMS      float64           `json:"wall_ms"`
	CPUMS       *float64          `json:"cpu_ms"`
	AllocBytes  int64             `json:"alloc_bytes"`
	GCCPUMS     float64           `json:"gc_cpu_ms"`
	Steps       []EngineRoundStep `json:"steps"`
	LedgerAsks  int64             `json:"ledger_asks"`
	LedgerLines int64             `json:"ledger_lines"`
	// Children is how many processes the round started: git, a launcher,
	// the runtime's list (runcost.Started); Starts the same by what each
	// ran ("git fetch": 1), absent from a round that started none and from
	// a release before.
	Children int64            `json:"children"`
	Starts   map[string]int64 `json:"starts,omitempty"`
	Unread   []string         `json:"unread,omitempty"`
	// Failed is why the round failed, "" for one that ran: a failed round
	// planned nothing and applied nothing.
	Failed string `json:"failed,omitempty"`
	// Waits is what a later round would do for an agent with nothing else
	// happening, "" for nothing: a start that waits, or an agent that fell
	// and is started again when its time comes.
	Waits string `json:"waits,omitempty"`
}

// EngineRoundStep is one step of a round, its wall time and the processes
// it started, a step run twice in a round counted once with both.
type EngineRoundStep struct {
	Step string  `json:"step"`
	MS   float64 `json:"ms"`
	// Children is how many processes the step started, absent for none.
	Children int64 `json:"children,omitempty"`
}

// EngineCost is what the Engine process has spent since it started: its CPU
// time (nil where unread, with why in Unread), what its heap was given, its
// collector's CPU as the Go runtime estimates it, and its calls into C,
// DuckDB's among them.
type EngineCost struct {
	CPUMS      *float64 `json:"cpu_ms"`
	AllocBytes int64    `json:"alloc_bytes"`
	GCCPUMS    float64  `json:"gc_cpu_ms"`
	CgoCalls   int64    `json:"cgo_calls"`
	Unread     []string `json:"unread,omitempty"`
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
