package spec

import (
	"context"
	"time"
)

// A SweepRule is how long one fleet's database keeps a session's detail:
// KeepDays, the setting that set it (From: skein.toml's [record] keep_days,
// machine.toml's [store] keep_days, or the default) and the hash of that
// file's version (Config, "" for the default), which its sweep's ledger
// lines name.
// Every is how often the Engine sweeps, and NoteKeepDays how long a long
// note's file is kept after its delivery.
type SweepRule struct {
	KeepDays     int
	From         string
	Config       string
	Every        time.Duration
	NoteKeepDays int
	// EdgeOKDays and EdgeFailedDays are how many days the rows of skein's
	// successful and failed outside calls are kept before a day of them is
	// rolled up and deleted; 0 sweeps none.
	EdgeOKDays, EdgeFailedDays int
	// MaxBytes is how big the database's file may grow: past it, the sweep
	// deletes its oldest rows until what it holds is under MaxBytes, and the
	// compaction after gives the file's space back. 0 sets no limit.
	MaxBytes int64
}

// A UsedSizer is a database that says how many bytes its rows hold now: its
// used blocks, which fall as soon as a delete is checkpointed, where its
// file's size falls only once it is compacted.
type UsedSizer interface { //nolint:iface // a port: database/store fills it and the Engine's process calls it, outside spec
	UsedBytes(ctx context.Context) (int64, error)
}

// An EdgeSweeper is a database that rolls up and deletes the rows of
// skein's outside calls of the days before okBefore, successful ones, and
// before failedBefore, failed ones.
type EdgeSweeper interface { //nolint:iface // a port: database/store fills it and the Engine's process calls it, outside spec
	SweepEdges(ctx context.Context, okBefore, failedBefore time.Time) ([]Swept, error)
}

// An EdgeTrimmer deletes the rows of skein's outside calls written before
// a cut-off, to any hour and with no day's rollup, and checkpoints, so what
// it held is free: a size limit's first step, before any detail goes.
type EdgeTrimmer interface { //nolint:iface // a port: database/store fills it and the Engine's process calls it, outside spec
	TrimEdges(ctx context.Context, before time.Time) (Swept, error)
}

// A Swept is what one sweep did to one detail table: the rows written
// before Cutoff it deleted, and those it kept because their session has no
// total yet (Waiting).
type Swept struct {
	Table   string
	Cutoff  time.Time
	Deleted int64
	Waiting int64
}

// A Sweeper is a database whose detail ages out: Sweep deletes each detail
// table's rows written before cutoff, of a session whose total is written
// or of none, keeping any row a kept row names, and then checkpoints.
type Sweeper interface { //nolint:iface // a port: database/store fills it and the Engine's process calls it, outside spec
	Sweep(ctx context.Context, cutoff time.Time) ([]Swept, error)
}

// A NoteKeeper is a database that says whether a long note's file is still
// needed: named by a note not yet taken, or by one taken at or after since.
type NoteKeeper interface { //nolint:iface // a port: database/store fills it and the Engine's process calls it, outside spec
	NoteNeeded(ctx context.Context, path string, since time.Time) (bool, error)
}

// NoteBodies are the long notes' files of a fleet's agents: Old lists those
// written before before, and Remove takes one away.
type NoteBodies interface { //nolint:iface // a port: facts/inbox fills it and the Engine's process calls it, outside spec
	Old(fleet string, before time.Time) ([]string, error)
	Remove(path string) error
}

// A CompactRule is when a database's file is compacted and how long the
// writer may be held for it: MinFree, the share of the file's blocks a
// delete freed (0.25 is a quarter), at or above which it runs; MaxReplay,
// the most statements the writer may commit while the copy is made; and
// Hold, the longest the writer and the reads wait for the replay and the
// swap, past which the compaction gives up and the file stays as it was.
// Disk, where set, reads the free space of the volume the file is on: a
// compaction runs only where it holds the copy twice over, and not where
// it is unread.
type CompactRule struct {
	MinFree   float64
	MaxReplay int
	Hold      time.Duration
	Disk      func() DiskReading
}

// A Compacted is what one compaction of a database's file did: its bytes
// (the file and its log) before and after, its blocks and how many were
// free when it began, the writer's statements run again on the copy, and
// how long it took. Skipped says why it did not run, "" when it ran.
type Compacted struct {
	Before, After int64
	Blocks, Free  int64
	Replayed      int
	Took          time.Duration
	Skipped       string
}

// A Compactor is a database whose file can be compacted: a fresh copy put
// in its place once a delete has freed at least rule's share of it, so the
// file gives back what the delete left. A compaction that fails leaves the
// file as it was and says why.
type Compactor interface { //nolint:iface // a port: database/store fills it and the Engine's process calls it, outside spec
	Compact(ctx context.Context, rule CompactRule) (Compacted, error)
}
