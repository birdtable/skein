package inbox

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Store is where an agent's notes wait until its session takes them.
// The package's functions go to the one the program wired with Use: Rows,
// the fleet's inbox table through the Engine, in skein and skein-engine,
// and Memory in a test. Where none was wired, every call but Watched is
// refused, naming it. A mark is the Store's own: Held gives one, and
// Handed and TakeTo take the notes up to it, so a note held after the read
// is never taken by it. Each write is made within the act of its caller's
// step (act) and bounds its own wait.
type Store interface {
	// Watched is the file the agent's FileChanged hook watches, which Post,
	// Nudge and Kick write.
	Watched(d paths.Dirs, project, agent string) (string, error)
	// Post holds n, its id set and its text cut, and writes Watched.
	Post(ctx context.Context, d paths.Dirs, project, agent string, n Note) error
	// Held is the notes not yet taken and past the mark past, by mark, each
	// Redelivered where a delivery handed it out unconfirmed, and the mark
	// of the last.
	Held(d paths.Dirs, project, agent string, past int) ([]Note, int, error)
	// Handed marks the notes up to mark handed out, and TakeTo takes them.
	Handed(d paths.Dirs, project, agent string, mark int) error
	TakeTo(ctx context.Context, d paths.Dirs, project, agent string, mark int) error
	// Drop withdraws the notes out names, held or not, with why.
	Drop(ctx context.Context, d paths.Dirs, project, agent string, out spec.LetGo) error
	// Nudge writes Watched; Kick too, unless a kick stands unanswered.
	Nudge(ctx context.Context, d paths.Dirs, project, agent string) error
	Kick(ctx context.Context, d paths.Dirs, project, agent string, at time.Time) error
}

var wired atomic.Pointer[Store] //nolint:gochecknoglobals // wired once at start, as the ledger's Book is

// Use makes s the Store. A program calls it once, before any command runs.
func Use(s Store) { wired.Store(&s) }

// store is the wired Store, unwired where none is, its reads of a fleet
// whose read is begun answered from one list (ReadOnce).
func store() Store {
	if s := wired.Load(); s != nil {
		return readOnce{*s}
	}
	return unwired{}
}

// errUnwired is every call to the inbox of a program that wired no Store.
var errUnwired = errors.New("the inbox has no store: the program wired none (inbox.Use)")

// unwired is the Store of a program that wired none: it knows the file the
// hook watches, which is the same for every Store, and refuses the rest,
// so a note is never held where no session reads it.
type unwired struct{}

var _ Store = unwired{}

func (unwired) Watched(d paths.Dirs, project, agent string) (string, error) {
	return wakePath(d, project, agent)
}
func (unwired) Post(context.Context, paths.Dirs, string, string, Note) error { return errUnwired }
func (unwired) Held(paths.Dirs, string, string, int) ([]Note, int, error) {
	return nil, 0, errUnwired
}
func (unwired) Handed(paths.Dirs, string, string, int) error                  { return errUnwired }
func (unwired) TakeTo(context.Context, paths.Dirs, string, string, int) error { return errUnwired }
func (unwired) Drop(context.Context, paths.Dirs, string, string, spec.LetGo) error {
	return errUnwired
}
func (unwired) Nudge(context.Context, paths.Dirs, string, string) error           { return errUnwired }
func (unwired) Kick(context.Context, paths.Dirs, string, string, time.Time) error { return errUnwired }
