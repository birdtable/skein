//go:build cgo

package store

// A note of a backup may have been taken since, and one sent since is not in
// it. So a restore takes over which notes wait from the database it
// replaces, and where that can't be read, leaves the backup's undelivered.

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// asideNote is why a note a restore leaves undelivered was dropped.
const asideNote = "set aside by a restore: it may have been delivered since the backup"

// noteKey is a note's own key in its fleet's inbox.
type noteKey struct{ machine, agent, id string }

// notesNow are the notes of a replaced database: held, which still wait, and
// when and why each other one was let go.
type notesNow struct {
	held []spec.HeldNote
	gone map[noteKey]spec.LetGo
}

// readNotesNow are project's notes in db, on every machine. The text of one
// that no longer waits is not read.
func readNotesNow(ctx context.Context, db *sql.DB, project string) (notesNow, error) {
	now := notesNow{gone: map[noteKey]spec.LetGo{}}
	rows, err := db.QueryContext(ctx, `SELECT machine, agent, id, from_agent, CASE WHEN taken_at IS NULL THEN "text" ELSE '' END, quiet,
		ticket, seen, hold, seq, "at", handed_at, taken_at, dropped_why FROM inbox WHERE project = ? ORDER BY machine, agent, seq`, project)
	if err != nil {
		return notesNow{}, fmt.Errorf("read %s's notes: %w", project, err)
	}
	defer rows.Close() //nolint:errcheck // a read
	for rows.Next() {
		n := spec.HeldNote{Project: project}
		var ticket, seen, hold, why sql.NullString
		var handed, taken sql.NullTime
		if err := rows.Scan(&n.Machine, &n.Agent, &n.ID, &n.From, &n.Text, &n.Quiet, &ticket, &seen, &hold, &n.Seq, &n.At,
			&handed, &taken, &why); err != nil {
			return notesNow{}, fmt.Errorf("read %s's notes: %w", project, err)
		}
		if taken.Valid {
			now.gone[noteKey{n.Machine, n.Agent, n.ID}] = spec.LetGo{At: taken.Time.UTC(), Why: why.String}
			continue
		}
		n.Ticket, n.Seen, n.Hold, n.Handed = ticket.String, seen.String, hold.String, handed.Time
		now.held = append(now.held, n)
	}
	if err := rows.Err(); err != nil {
		return notesNow{}, fmt.Errorf("read %s's notes: %w", project, err)
	}
	return now, nil
}

// takeNotes leaves waiting in project's inbox the notes now holds and no
// other. A note let go since is marked as it was; one now does not know is
// dropped at at, and those are returned. Each keeps its row and its text.
func (w *Writer) takeNotes(ctx context.Context, project string, now notesNow, at time.Time) (aside []spec.HeldNote, err error) {
	err = w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		aside = nil // a write is run again where its batch failed
		past, err := waitsNoMore(ctx, tx, project, now.held)
		if err != nil {
			return err
		}
		for _, n := range past {
			gone, known := now.gone[noteKey{n.Machine, n.Agent, n.ID}]
			if !known {
				gone = spec.LetGo{At: at, Why: asideNote}
				aside = append(aside, n)
			}
			if err := letNoteGo(ctx, tx, n, gone); err != nil {
				return err
			}
		}
		for _, n := range now.held {
			if err := carryNote(ctx, tx, n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("take over which of %s's notes wait: %w", project, err)
	}
	return aside, nil
}

// waitsNoMore are project's notes still waiting in its inbox that are not
// among held, oldest first, their texts not read.
func waitsNoMore(ctx context.Context, tx *sql.Tx, project string, held []spec.HeldNote) (past []spec.HeldNote, err error) {
	waits := make(map[noteKey]bool, len(held))
	for _, n := range held {
		waits[noteKey{n.Machine, n.Agent, n.ID}] = true
	}
	err = eachRow(ctx, tx, `SELECT machine, agent, id, from_agent, "at" FROM inbox WHERE project = ? AND taken_at IS NULL ORDER BY "at", id`, project,
		func(scan func(...any) error) error {
			n := spec.HeldNote{Project: project}
			err := scan(&n.Machine, &n.Agent, &n.ID, &n.From, &n.At)
			if err == nil && !waits[noteKey{n.Machine, n.Agent, n.ID}] {
				past = append(past, n)
			}
			return err
		})
	return past, err
}
