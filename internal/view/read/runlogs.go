package read

// The run logs, fed to the index: each project's, at most once in
// runlog.FetchEvery, behind the answer, so no answer waits on a fetch.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
)

// runLogBudget bounds one feed of a project's run logs: a fetch, a listing
// and a blame of each log that changed.
const runLogBudget = 30 * time.Second

// feedRunLogs hands f's run logs to the index, each place at most once in
// runlog.FetchEvery. A log not read now is read the next time.
func (r *Reader) feedRunLogs(f *formation.Formation) {
	if r.cfg.Store == nil || r.cfg.RunLogs == nil {
		return
	}
	now := r.cfg.Now()
	for _, l := range f.RunLogs() {
		key := l.Repo + ":" + l.Folder()
		r.mu.Lock()
		last, _ := r.fedLogs.get(key)
		due := now.Sub(last) >= runlog.FetchEvery
		if due {
			r.fedLogs.put(key, now)
		}
		r.mu.Unlock()
		if !due {
			continue
		}
		src, err := r.cfg.RunLogs(f, l.Runs)
		ix, ok := src.(runlog.Indexed)
		if err != nil || !ok {
			continue
		}
		rd := runlog.ReadingOf(f, l.Repo)
		r.bg.Lock()
		open := !r.closed
		if open {
			r.live.Add(1)
		}
		r.bg.Unlock()
		if !open {
			return
		}
		go func() {
			defer r.live.Done()
			ctx, cancel := context.WithTimeout(context.Background(), runLogBudget)
			defer cancel()
			_ = runlog.FeedLogs(ctx, r.cfg.Store, ix, rd) //nolint:errcheck // read again the next time
		}()
	}
}
