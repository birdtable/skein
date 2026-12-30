package process

// The compaction after a sweep: a database whose sweep deleted rows gets a
// fresh copy of its file in its place, so the file gives back what the
// delete freed, and its ledger says what that did, or why it did not run.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CompactedLine is the ledger line after head on machine's chain that says
// what a compaction of project's database did at at, or why it did not.
type CompactedLine func(head spec.Head, machine, project string, at time.Time, c spec.Compacted, err error) ([]byte, error)

// compact compacts name's database under c.Compact and says in its ledger
// what it did. One that failed is said in the Engine's log too, and the
// Engine goes on (R9).
func compact(ctx context.Context, c Config, name string, db FleetDatabase) {
	cp, ok := db.(spec.Compactor)
	if !ok || c.Compacted == nil {
		return
	}
	say := said(c.Say)
	got, err := cp.Compact(ctx, c.Compact)
	if err != nil {
		say("%s's database was not compacted, its file left as it was: %v", name, err)
	}
	head, herr := db.Head(ctx, c.Machine)
	var b []byte
	if herr == nil {
		b, herr = c.Compacted(head, c.Machine, name, time.Now(), got, err)
	}
	if herr == nil {
		_, herr = db.Append(ctx, b)
	}
	if herr != nil {
		say("%s's history does not say what its compaction did: %v", name, herr)
	}
}

// compactMachine compacts the machine's database under c.Compact. It keeps
// no ledger, so one that failed is said in the Engine's log alone, and its
// writer's jobs row says so for doctor; the Engine goes on (R9).
func compactMachine(ctx context.Context, c Config, db any) {
	cp, ok := db.(spec.Compactor)
	if !ok {
		return
	}
	if _, err := cp.Compact(ctx, c.Compact); err != nil {
		said(c.Say)("the machine's database was not compacted, its file left as it was: %v", err)
	}
}
