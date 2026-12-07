package cmd

// The hook events: status, the fleet commands and the plan take a live
// session's state from its last hook event first, read through the index after
// the project's spool is fed to it.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/view/read"
)

// hookBudget bounds a command's read of the hook events, and hookRound
// the round that writes what the spool fed: a round past it leaves the
// rest to the next, and the list and the records decide until the index
// holds the spool to its end.
const (
	hookBudget = 5 * time.Second
	hookRound  = 2 * time.Second
)

// hookDays is how far back a command feeds the spool: the day before, for
// a session that runs over midnight. The view feeds the index's whole keep.
const hookDays = 24 * time.Hour

// readHooks is the hook events' last word, from the spool under d, on project's
// matched sessions, nil where they could not be read: then the list and the
// records decide, and each state names its source. A seam for the tests.
var readHooks = func(d paths.Dirs, project string, found map[string][]spec.SessionRead) map[string]*state.HookReading {
	sessions := observe.SessionsOf(found)
	if len(sessions) == 0 {
		return nil
	}
	dir, err := spool.Dir(d, project)
	if err != nil {
		return nil
	}
	x, err := openIndex(d)
	if err != nil {
		return nil
	}
	defer x.Close()
	ctx, cancel := context.WithTimeout(context.Background(), hookBudget)
	defer cancel()
	fd := x.Feeder()
	hx := observe.HookIndex{Held: fd, Latest: read.HookLatest(x.Read()), Rows: statusread.LastHooks{State: d.State, List: Engine.List, Reads: EngineReads}.For(project), Feed: func(ctx context.Context, dirs []string, since time.Time) error {
		for _, d := range dirs {
			if err := spool.Feed(ctx, fd, d, since); err != nil {
				return err
			}
		}
		_, err := fd.Flush(ctx, index.Budget{Time: hookRound})
		return err
	}}
	hooks, err := observe.Hooks(ctx, hx, []string{dir}, time.Now().Add(-hookDays), sessions)
	if err != nil {
		return nil
	}
	return hooks
}
