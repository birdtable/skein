package read

// The spools, fed to the index: each project's hook
// events, behind the answer, so no answer waits on a day's first read.

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
)

// spoolBudget bounds one feed of every project's spool: on a first read,
// the days the index keeps, then only the lines written since.
const spoolBudget = 30 * time.Second

// feedSpools hands each project's spool to the index, one feed at a time:
// an answer while one is under way starts none, and the next reads on.
func (r *Reader) feedSpools(projects []spec.OpenedProject[*formation.Formation]) {
	if r.cfg.Store == nil {
		return
	}
	var dirs []string
	for _, p := range projects {
		if p.Formation != nil {
			dirs = append(dirs, filepath.Join(r.cfg.Dirs.State, p.Formation.Project, "events"))
		}
	}
	if len(dirs) == 0 {
		return
	}
	r.mu.Lock()
	busy := r.feedingSpools
	r.feedingSpools = true
	r.mu.Unlock()
	if busy {
		return
	}
	done := func() {
		r.mu.Lock()
		r.feedingSpools = false
		r.mu.Unlock()
	}
	r.bg.Lock()
	open := !r.closed
	if open {
		r.live.Add(1)
	}
	r.bg.Unlock()
	if !open {
		done()
		return
	}
	since := r.cfg.Now().Add(-index.EventsKeep)
	go func() {
		defer r.live.Done()
		defer done()
		ctx, cancel := context.WithTimeout(context.Background(), spoolBudget)
		defer cancel()
		for _, dir := range dirs {
			_ = spool.Feed(ctx, r.cfg.Store, dir, since) //nolint:errcheck // read on the next time
		}
	}()
}
