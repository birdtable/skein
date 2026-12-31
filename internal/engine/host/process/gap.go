package process

// The time the engine was down, said in each fleet's ledger as it starts
// again: nothing done in that time was recorded.

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DownLine is the ledger line after head on machine's chain that says
// project's engine was down from from to to, as the bytes a store appends.
type DownLine func(head spec.Head, machine, project string, from, to time.Time) ([]byte, error)

// saysDown adds to the ledger of each fleet owned, on this machine's chain,
// one line for the time since the engine was last known up: the last time
// the run before this one said so in the machine's database (the run this
// start recorded is the last of the machine's runs). No run before this one
// is a first start, and says nothing. A run that can't be read, or a line
// that can't be added, is said and the engine goes on (R9).
func (f *Fleets) saysDown(ctx context.Context, c Config, now time.Time, say func(string, ...any)) {
	if c.Down == nil {
		return
	}
	machine := c.Machine
	f.mu.Lock()
	runs, ok := f.machine.(spec.EngineRuns)
	f.mu.Unlock()
	if !ok || machine == "" {
		return
	}
	all, err := runs.RunsOfEngine(ctx, machine)
	if err != nil {
		say("no fleet's history says how long the engine was down: when it was last up can't be read: %v", err)
		return
	}
	if len(all) < 2 {
		return
	}
	from := all[len(all)-2].LastSeenAt
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(f.dbs)) {
		db := f.dbs[name]
		head, err := db.Head(ctx, machine)
		var line []byte
		if err == nil {
			line, err = c.Down(head, machine, name, from, now)
		}
		if err == nil {
			_, err = db.Append(ctx, line)
		}
		if err != nil {
			say("%s's history does not say how long the engine was down: %v", name, err)
		}
	}
}
