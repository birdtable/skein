//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EventsOfKind are project's event rows of kind, of every kind when "", from
// from to to, inclusive, oldest first, with the keys a reader of the spool's lines counts by: id,
// time, machine, agent, session, kind, source, native name and data.
func (w *Writer) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) (out []spec.SpoolEvent, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT id, "at", machine, agent, session_id, kind, src, native,
		fields::VARCHAR, data_digest FROM events
		WHERE project = ? AND (? = '' OR kind = ?) AND "at" >= ? AND "at" <= ? ORDER BY "at", id`,
		project, kind, kind, from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("read %s's %s events: %w", project, kind, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		e := spec.SpoolEvent{Project: project}
		var machine, agent, session, native, fields, digest sql.NullString
		if err := rows.Scan(&e.ID, &e.TS, &machine, &agent, &session, &e.Kind, &e.Src, &native, &fields, &digest); err != nil {
			return nil, fmt.Errorf("read %s's %s events: %w", project, kind, err)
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
