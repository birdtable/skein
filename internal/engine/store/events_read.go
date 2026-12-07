//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EventsOfKind are project's event rows of kind from from to to, inclusive,
// oldest first, with the keys a reader of the spool's lines counts by: id,
// time, machine, agent, session, kind, source, native name and data.
func (w *Writer) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT id, "at", machine, agent, session_id, kind, src, native,
		fields::VARCHAR, data_digest FROM events
		WHERE project = ? AND kind = ? AND "at" >= ? AND "at" <= ? ORDER BY "at", id`,
		project, kind, from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("read %s's %s events: %w", project, kind, err)
	}
	return eventRows(rows, project, project+"'s "+kind)
}

var _ spec.MachineEventReads = (*Writer)(nil)

// MachineEventsOfKind are the machine's event rows, those of no project,
// of kind as spec.KindAsked reads it, from from to to, inclusive, oldest
// first, with the keys EventsOfKind's have.
func (w *Writer) MachineEventsOfKind(ctx context.Context, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	family := strings.HasSuffix(kind, ".")
	rows, err := w.s.db.QueryContext(ctx, `SELECT id, "at", machine, agent, session_id, kind, src, native,
		fields::VARCHAR, data_digest FROM events
		WHERE project IS NULL AND (? = '' OR (? AND starts_with(kind, ?)) OR (NOT ? AND kind = ?))
		AND "at" >= ? AND "at" <= ? ORDER BY "at", id`,
		kind, family, kind, family, kind, from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("read the machine's %s events: %w", kind, err)
	}
	return eventRows(rows, "", "the machine's "+kind)
}

// eventRows are rows' events, each of project, and closes rows; what says
// whose events they are in an error.
func eventRows(rows *sql.Rows, project, what string) (out []spec.SpoolEvent, err error) {
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		e := spec.SpoolEvent{Project: project}
		var machine, agent, session, native, fields, digest sql.NullString
		if err := rows.Scan(&e.ID, &e.TS, &machine, &agent, &session, &e.Kind, &e.Src, &native, &fields, &digest); err != nil {
			return nil, fmt.Errorf("read %s events: %w", what, err)
		}
		e.Machine, e.Agent, e.Session = machine.String, agent.String, session.String
		e.Native, e.DataBlob = native.String, digest.String
		if fields.Valid {
			if err := json.Unmarshal([]byte(fields.String), &e.Data); err != nil {
				return nil, fmt.Errorf("the data of the event %s: %w", e.ID, err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
