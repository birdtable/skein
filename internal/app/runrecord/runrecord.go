// Package runrecord keeps the record of one run that changes something in
// the run log (A-44, #3557), through go-run's runlog: what was typed, with
// secrets taken out, each change as the run printed it, and how it ended.
// The record opens at the first change, so a run that changes nothing
// leaves nothing, and a run killed halfway leaves one that started and never
// finished. The file, its path and its move aside, is facts/clirun's; which
// run keeps one, and its words, are the command root's.
//
// Growth is held without a lock: a record keeps Kept changes and counts the
// rest, so a long watch's record stays one line of bounded size, and a full
// log is moved aside before a record opens.
package runrecord

import (
	"sync"

	"github.com/birdtable/go-run/runlog"

	"github.com/birdtable/skein/internal/facts/clirun"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/redact"
)

// Kept is how many changes one record keeps; the rest are counted under
// changes_not_kept.
const Kept = 200

// A Journal is one run's record, begun at its first change.
type Journal struct {
	log  runlog.Log
	argv []string

	mu    sync.Mutex
	h     *runlog.Handle
	begun error
	kept  int
	over  int
}

// Open is the record of the run argv makes under d, nothing written yet; an
// error where the state folder is not known.
func Open(d paths.Dirs, argv []string) (*Journal, error) {
	p, err := clirun.Path(d)
	if err != nil {
		return nil, err
	}
	clean := make([]string, len(argv))
	for i, a := range argv {
		clean[i] = redact.Shapes().String(a)
	}
	return &Journal{log: runlog.Log{Path: p}, argv: clean}, nil
}

// Path is the log the record goes to.
func (j *Journal) Path() string { return j.log.Path }

// Change records line, opening the record on the first.
func (j *Journal) Change(line string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h == nil && j.begun == nil {
		clirun.MoveAside(j.log.Path)
		j.h, j.begun = j.log.Begin(j.argv, nil)
	}
	if j.kept >= Kept {
		j.over++
		return
	}
	j.kept++
	j.h.Change(redact.Shapes().String(line))
}

// Finish closes the record with code, the closing word and its sentence,
// and is the first failure to write it, Begin's among them; nil for a run
// that changed nothing.
func (j *Journal) Finish(code int, word, what string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h == nil {
		return j.begun
	}
	if j.over > 0 {
		j.h.Set("changes_not_kept", j.over)
	}
	return j.h.Finish(code, word, what)
}
