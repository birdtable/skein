//go:build cgo

package store

// A fleet's restore goes back in time, and what holds an agent down may not:
// a stop a person made after the backup is in the database that is replaced
// and nowhere else. So the holds of that one are read first and written to
// the restore's copy, with the ledger's line that says so, before the copy
// takes the database's place: a stop or a failure at any moment leaves the
// old database, or the new one with both.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A FleetRestore is what a fleet's restore is of: Backup put in the place of
// Project's closed database at Path, at the time At, its lines on Machine's
// chain.
type FleetRestore struct {
	Project, Machine, Backup, Path string
	At                             time.Time
}

// Restored is what a fleet's restore changed in the backup's copy, for the
// ledger line that says so: Held are the holds of the replaced database, all
// kept, or Unread why they could not be read, and Aside is what the backup
// still had to do, none of it left to do. Notes are the backup's that wait no
// more though the replaced database did not say they were taken, or could
// not: NotesUnread is why.
type Restored struct {
	Held        []spec.StopHold
	Unread      error
	Aside       []spec.Queued
	Notes       []spec.HeldNote
	NotesUnread error
	now         notesNow
}

// RestoreFleet is Restore of a fleet's database, the restored one holding
// every hold of the replaced one as well as the backup's own; a
// person's stop in the backup stays over any other hold. It holds none of
// the backup's approvals, since one of them may be spent by now: each is
// good again once it is given again. What the backup still had to do is set
// aside, so none of it reads as waiting now: a round queues again each start
// still needed. The notes that wait in it are those that waited in the
// replaced one, and none where that is unread. line answers the ledger line
// the restored one starts with.
func RestoreFleet(ctx context.Context, r FleetRestore, line func(Restored) ([]byte, error)) (string, error) {
	return restore(ctx, r.Backup, r.Path, r.At, func(ctx context.Context, part string) error {
		return writeRestored(ctx, part, r, replacedBy(ctx, r), line)
	}, move)
}

// replacedBy reads what r keeps of the closed database it replaces, which is
// not made where there is none.
func replacedBy(ctx context.Context, r FleetRestore) Restored {
	unread := func(err error) Restored { return Restored{Unread: err, NotesUnread: err} }
	if _, err := os.Lstat(r.Path); err != nil {
		return unread(fmt.Errorf("read the database of %s that is replaced: %w", r.Project, err))
	}
	s, err := Open(ctx, r.Path)
	if err != nil {
		return unread(err)
	}
	var done Restored
	if done.Held, done.Unread = readHolds(ctx, s.db, r.Project); done.Unread == nil {
		done.Unread = wholeHolds(done.Held)
	}
	done.now, done.NotesUnread = readNotesNow(ctx, s.db, r.Project)
	if err := s.Close(); err != nil {
		return unread(err)
	}
	if done.Unread != nil {
		done.Held = nil
	}
	return done
}

// writeRestored writes what r's database is restored with to its copy part:
// done's holds and notes, no work and no approval of the backup, and line's
// line. Its
// live tables are made first where the backup is from before one of them.
func writeRestored(ctx context.Context, part string, r FleetRestore, done Restored, line func(Restored) ([]byte, error)) (err error) {
	s, err := Open(ctx, part)
	if err != nil {
		return err
	}
	if err := makeLive(ctx, s.db, fleetScope); err != nil {
		return errors.Join(err, s.Close())
	}
	w, err := start(ctx, s)
	if err != nil {
		return err
	}
	err = w.putRestored(ctx, r, done, line)
	if err = errors.Join(err, w.Close()); err != nil {
		return err
	}
	// The copy alone is moved, so a write still in its log would be lost.
	if _, err := os.Lstat(filepath.Clean(part + ".wal")); err == nil {
		return errors.New("the copy's last writes are still in its log")
	}
	return nil
}

// putRestored is writeRestored's writes, on the open copy.
func (w *Writer) putRestored(ctx context.Context, r FleetRestore, done Restored, line func(Restored) ([]byte, error)) (err error) {
	if done.Aside, err = w.setAside(ctx, r.Project); err != nil {
		return err
	}
	if done.Notes, err = w.takeNotes(ctx, r.Project, done.now, r.At); err != nil {
		return err
	}
	if _, err := w.KeepHolds(ctx, done.Held, false); err != nil {
		return err
	}
	b, err := line(done)
	if err != nil {
		return err
	}
	if err := w.RecordLine(ctx, r.Project, b); err != nil {
		return err
	}
	return w.PutGiven(ctx, r.Project, r.Machine, spec.Given{Approvals: []spec.GivenApproval{}})
}
