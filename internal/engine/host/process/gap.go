package process

// The time the engine was down, said in each fleet's ledger as it starts
// again: nothing done in that time was recorded.

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// saysDown adds to the ledger of each fleet owned, on this machine's chain,
// one line for the time since the engine was last known up, as folder's beat
// says. No beat is a first start, and says nothing. A beat that can't be
// read, or a line that can't be added, is said and the engine goes on (R9).
func (f *Fleets) saysDown(ctx context.Context, folder, machine string, now time.Time, say func(string, ...any)) {
	b, err := os.ReadFile(filepath.Join(folder, spec.EngineBeatFile)) //nolint:gosec // the engine's own file in its own folder
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var from time.Time
	if err == nil {
		from, err = time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	}
	if err != nil {
		say("no fleet's ledger says how long the engine was down: when it was last up can't be read: %v", err)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(f.dbs)) {
		db := f.dbs[name]
		head, err := db.Head(ctx, machine)
		var line []byte
		if err == nil {
			line, err = ledger.Next(head, ledger.Line{Machine: machine, At: now.UTC(), Project: name,
				Action: ledger.Gap, By: "engine", Reason: ledger.DownReason(from, now)})
		}
		if err == nil {
			_, err = db.Append(ctx, line)
		}
		if err != nil {
			say("%s's ledger does not say how long the engine was down: %v", name, err)
		}
	}
}
