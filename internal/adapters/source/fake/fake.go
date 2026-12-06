// Package fake is a Source held in memory, a Tracker and a CI both, for the
// contract suite and for tests that need work items or proofs without a
// tracker or a CI to read them from.
package fake

import (
	"fmt"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Source answers from what it was given, Page at a time. Its cursor is the
// offset of the next item or proof, its own word. Down, when set, is why it
// cannot read: every read is then ErrUnread with that reason, never an empty
// page (R5).
type Source struct {
	Work   []spec.WorkItem
	Proofs []spec.Proof
	// Page is how many a read returns at most, 0 for all.
	Page int
	// Patterns are the fields each pattern's tickets carry.
	Patterns map[string][]spec.FieldSpec
	// Down is why it cannot read, "" when it can.
	Down string
	// Written is each WriteBack's status, by the item's external id.
	Written map[string]string
}

var (
	_ spec.Tracker = (*Source)(nil)
	_ spec.CI      = (*Source)(nil)
)

// Items is the work items from cursor on, a page of them, and the cursor
// after them.
func (s *Source) Items(cursor spec.Cursor) ([]spec.WorkItem, spec.Cursor, error) {
	return read(s, s.Work, cursor)
}

// Runs is the proofs from cursor on, a page of them, and the cursor after
// them.
func (s *Source) Runs(cursor spec.Cursor) ([]spec.Proof, spec.Cursor, error) {
	return read(s, s.Proofs, cursor)
}

// Fields is the fields pattern's tickets carry, or ErrUnread naming a
// pattern it was given nothing for.
func (s *Source) Fields(pattern string) ([]spec.FieldSpec, error) {
	if s.Down != "" {
		return nil, fmt.Errorf("%w: %s", spec.ErrUnread, s.Down)
	}
	f, ok := s.Patterns[pattern]
	if !ok {
		return nil, fmt.Errorf("%w: no fields for pattern %q", spec.ErrUnread, pattern)
	}
	return f, nil
}

// WriteBack records status for item.
func (s *Source) WriteBack(item spec.WorkItem, status string) error {
	if s.Down != "" {
		return fmt.Errorf("%w: %s", spec.ErrUnread, s.Down)
	}
	if s.Written == nil {
		s.Written = map[string]string{}
	}
	s.Written[item.ExternalID] = status
	return nil
}

// read is a page of all from cursor on. An unread read hands the cursor it
// was given back, so the next read resumes where this one could not.
func read[T any](s *Source, all []T, cursor spec.Cursor) ([]T, spec.Cursor, error) {
	if s.Down != "" {
		return nil, cursor, fmt.Errorf("%w: %s", spec.ErrUnread, s.Down)
	}
	from := 0
	if cursor != "" {
		n, err := strconv.Atoi(string(cursor))
		if err != nil || n < 0 || n > len(all) {
			return nil, cursor, fmt.Errorf("%w: cursor %q is not one this source gave", spec.ErrUnread, cursor)
		}
		from = n
	}
	to := len(all)
	if s.Page > 0 {
		to = min(to, from+s.Page)
	}
	return append([]T(nil), all[from:to]...), spec.Cursor(strconv.Itoa(to)), nil
}
