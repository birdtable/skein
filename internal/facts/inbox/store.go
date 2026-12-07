package inbox

import (
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A Store is where an agent's notes wait until its session takes them.
// The package's functions go to the one the program wired with Use; File,
// the inbox file in skein's state folder, where none was. A mark is the
// Store's own: Held gives one, and Handed and TakeTo take the notes up to
// it, so a note held after the read is never taken by it.
type Store interface {
	// Watched is the file the agent's FileChanged hook watches, which Post,
	// Nudge and Kick write.
	Watched(d paths.Dirs, project, agent string) (string, error)
	// Post holds n, its id set and its text cut, and writes Watched.
	Post(d paths.Dirs, project, agent string, n Note) error
	// Held is the notes not yet taken and past the mark past, by mark, each
	// Redelivered where a delivery handed it out unconfirmed, and the mark
	// of the last.
	Held(d paths.Dirs, project, agent string, past int) ([]Note, int, error)
	// Handed marks the notes up to mark handed out, and TakeTo takes them.
	Handed(d paths.Dirs, project, agent string, mark int) error
	TakeTo(d paths.Dirs, project, agent string, mark int) error
	// Drop withdraws the note id, held or not, with why.
	Drop(d paths.Dirs, project, agent, id, why string, at time.Time) error
	// Nudge writes Watched; Kick too, unless a kick stands unanswered.
	Nudge(d paths.Dirs, project, agent string) error
	Kick(d paths.Dirs, project, agent string, at time.Time) error
}

// File is the Store that keeps an agent's notes in its inbox file,
// inbox.jsonl in its folder, appended to and never rewritten, with the
// handed and taken marks beside it as line counts.
type File struct{}

var _ Store = File{}

// Watched is Store's: the inbox file itself.
func (File) Watched(d paths.Dirs, project, agent string) (string, error) {
	return filePath(d, project, agent)
}

var wired atomic.Pointer[Store] //nolint:gochecknoglobals // wired once at start, as the ledger's Book is

// Use makes s the Store. A program calls it once, before any command runs.
func Use(s Store) { wired.Store(&s) }

// store is the wired Store, File where none is.
func store() Store {
	if s := wired.Load(); s != nil {
		return *s
	}
	return File{}
}
