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

// eventPageRows bounds the rows one page's query sorts out.
const eventPageRows = 2000

// EventsOfKind are project's event rows of kind, of every kind when "", from
// from to to, inclusive, oldest first, with the keys a reader of the spool's lines counts by: id,
// time, machine, agent, session, kind, source, native name and data.
func (w *Writer) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) (out []spec.SpoolEvent, err error) {
	var after *spec.EventCursor
	for {
		page, more, err := w.EventPage(ctx, project, kind, from, to, after)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if !more {
			return out, nil
		}
		last := page[len(page)-1]
		after = &spec.EventCursor{At: last.TS, ID: last.ID}
	}
}

// EventPage is one page of EventsOfKind: the rows after after, from the
// start when nil, up to spec.EventPageBytes, and whether more follow.
func (w *Writer) EventPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) (out []spec.SpoolEvent, more bool, err error) {
	var last spec.EventCursor
	if after != nil {
		last = *after
	}
	rows, err := w.s.db.QueryContext(ctx, `SELECT id, "at", machine, agent, session_id, kind, src, native,
		fields::VARCHAR, data_digest FROM events
		WHERE project = ? AND (? = '' OR kind = ?) AND "at" >= ? AND "at" <= ?
			AND (? OR "at" > ? OR ("at" = ? AND id > ?)) ORDER BY "at", id LIMIT ?`,
		project, kind, kind, from.UTC(), to.UTC(),
		after == nil, last.At.UTC(), last.At.UTC(), last.ID, eventPageRows+1)
	if err != nil {
		return nil, false, fmt.Errorf("read %s's %s events: %w", project, kind, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	size := 0
	for rows.Next() {
		e := spec.SpoolEvent{Project: project}
		var machine, agent, session, native, fields, digest sql.NullString
		if err := rows.Scan(&e.ID, &e.TS, &machine, &agent, &session, &e.Kind, &e.Src, &native, &fields, &digest); err != nil {
			return nil, false, fmt.Errorf("read %s's %s events: %w", project, kind, err)
		}
		e.Machine, e.Agent, e.Session = machine.String, agent.String, session.String
		e.Native, e.DataBlob = native.String, digest.String
		if fields.Valid {
			if err := json.Unmarshal([]byte(fields.String), &e.Data); err != nil {
				return nil, false, fmt.Errorf("the data of the event %s: %w", e.ID, err)
			}
		}
		line, err := json.Marshal(e)
		if err != nil {
			return nil, false, fmt.Errorf("the size of the event %s: %w", e.ID, err)
		}
		size += len(line) + 1
		if len(out) == eventPageRows || len(out) > 0 && size > spec.EventPageBytes {
			return out, true, nil
		}
		out = append(out, e)
	}
	return out, false, rows.Err()
}
