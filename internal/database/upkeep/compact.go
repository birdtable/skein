package upkeep

// The compaction after a sweep, or one ordered: the database gets a fresh copy
// of its file in its place, so the file gives back what a delete freed, and
// its ledger says what that did, or why it did not run.

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The rule of every compaction: a quarter of the file free, the writer
// held for its replay and swap within the slow-statement line (250 ms) with
// room to spare, and a replay no longer than that hold takes.
const (
	compactMinFree   = 0.25
	compactHold      = 150 * time.Millisecond
	compactMaxReplay = 2000
)

// CompactRuleOn is the rule a database is compacted under, disk reading the
// free space of the volume the databases are on.
func CompactRuleOn(disk func() spec.DiskReading) spec.CompactRule {
	return spec.CompactRule{MinFree: compactMinFree, Hold: compactHold, MaxReplay: compactMaxReplay, Disk: disk}
}

// compact compacts the database of fleet, machineKey for the machine's, under
// rule and answers what that did. One that failed is said by k.Say too. A
// fleet's ledger says either; the machine's database keeps none, and its
// writer's jobs row says a failure for doctor.
func (k *Keeper) compact(ctx context.Context, rule spec.CompactRule, fleet string, db io.Closer) (spec.Compacted, error) {
	whose := fleet
	if fleet == machineKey {
		whose = "the machine"
	}
	cp, ok := db.(spec.Compactor)
	if !ok {
		return spec.Compacted{}, fmt.Errorf("%s's database is of a kind that is not compacted", whose)
	}
	got, err := cp.Compact(ctx, rule)
	if err != nil {
		k.say("%s's database was not compacted, its file left as it was: %v", whose, err)
	}
	if fleet == machineKey {
		return got, err
	}
	line, herr := ledger.CompactedLine(k.Host, fleet, k.By, k.now(), got, err)
	if herr == nil {
		// Whoever ordered it may have gone, and the line is still owed.
		herr = k.tell(context.WithoutCancel(ctx), fleet, db, line)
	}
	if herr != nil {
		k.say("%s's history does not say what its compaction did: %v", fleet, herr)
	}
	return got, err
}
