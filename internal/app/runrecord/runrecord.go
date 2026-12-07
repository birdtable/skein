// Package runrecord keeps the record of one run that changes something,
// through spec.RunRecords: what was typed, with secrets taken out, each
// change as the run printed it, and how it ended. The record opens at the
// first change, so a run that changes nothing leaves nothing, and a run
// killed halfway leaves one that started and never finished. Where the
// records go is the implementation's; which run keeps one, and its words,
// are the command root's.
//
// Growth is held without a lock: a record keeps Kept changes and counts the
// rest, so a long watch's record stays of bounded size.
package runrecord

import (
	"sync"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Kept is how many changes one record keeps; the rest are counted under
// changes_not_kept.
const Kept = 200

// A Journal is one run's record, begun at its first change.
type Journal struct {
	to   spec.RunRecords
	argv []string

	mu    sync.Mutex
	h     spec.RunRecord
	begun error
	kept  int
	over  int
}

// Open is the record of the run argv makes, to be kept in to, nothing
// written yet.
func Open(to spec.RunRecords, argv []string) *Journal {
	clean := make([]string, len(argv))
	for i, a := range argv {
		clean[i] = redact.Shapes().String(a)
	}
	return &Journal{to: to, argv: clean}
}

// Where names the place the record goes.
func (j *Journal) Where() string { return j.to.Where() }

// Change records line, opening the record on the first.
func (j *Journal) Change(line string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h == nil && j.begun == nil {
		j.h, j.begun = j.to.Begin(j.argv)
	}
	if j.h == nil {
		return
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
