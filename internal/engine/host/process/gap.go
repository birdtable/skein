package process

// The time the engine was down, said in each fleet's ledger as it starts
// again: nothing done in that time was recorded.

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DownLine is the ledger line after head on machine's chain that says
// project's engine was down from from to to, as the bytes a store appends.
type DownLine func(head spec.Head, machine, project string, from, to time.Time) ([]byte, error)

// saysDown adds to the ledger of each fleet owned, on this machine's chain,
// one line for the time since the engine was last known up, as folder's beat
// says. No beat is a first start, and says nothing. A beat that can't be
// read, or a line that can't be added, is said and the engine goes on (R9).
func (f *Fleets) saysDown(ctx context.Context, c Config, now time.Time, say func(string, ...any)) {
	if c.Down == nil {
		return
	}
	folder, machine := cmp.Or(c.Beat, c.Folder), c.Machine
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
			line, err = c.Down(head, machine, name, from, now)
		}
		if err == nil {
			_, err = db.Append(ctx, line)
		}
		if err != nil {
			say("%s's ledger does not say how long the engine was down: %v", name, err)
		}
	}
}
