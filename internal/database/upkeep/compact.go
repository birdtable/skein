package upkeep

// The compaction after a sweep: a database whose sweep deleted rows gets a
// fresh copy of its file in its place, so the file gives back what the
// delete freed, and its ledger says what that did, or why it did not run.

import (
	"context"
	"io"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// compact compacts name's database under rule and says in its ledger
// what it did. One that failed is said by k.Say too, and the
// loop goes on (R9).
func (k *Keeper) compact(ctx context.Context, rule spec.CompactRule, name string, db io.Closer) {
	cp, ok := db.(spec.Compactor)
	if !ok {
		return
	}
	got, err := cp.Compact(ctx, rule)
	if err != nil {
		k.say("%s's database was not compacted, its file left as it was: %v", name, err)
	}
	herr := k.tell(ctx, db, func(head spec.Head) ([]byte, error) {
		return ledger.CompactedLine(head, k.Host, name, k.now(), got, err)
	})
	if herr != nil {
		k.say("%s's history does not say what its compaction did: %v", name, herr)
	}
}

// compactMachine compacts the machine's database under rule. It keeps
// no ledger, so one that failed is said by k.Say alone, and its
// writer's jobs row says so for doctor; the loop goes on (R9).
func (k *Keeper) compactMachine(ctx context.Context, rule spec.CompactRule, db io.Closer) {
	cp, ok := db.(spec.Compactor)
	if !ok {
		return
	}
	if _, err := cp.Compact(ctx, rule); err != nil {
		k.say("the machine's database was not compacted, its file left as it was: %v", err)
	}
}
