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
func (w *Writer) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	return pagesOf(ctx, w.EventPage, project, kind, from, to)
}

// A pageRead reads one page of a fleet's events of kind from from to to,
// after after, and says whether more follow.
type pageRead func(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error)

// pagesOf are the events of every page read gives, from the first on.
func pagesOf(ctx context.Context, read pageRead, project, kind string, from, to time.Time) (out []spec.SpoolEvent, err error) {
	var after *spec.EventCursor
	for {
		got, more, err := read(ctx, project, kind, from, to, after)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
		if !more {
			return out, nil
		}
		last := got[len(got)-1]
		after = &spec.EventCursor{At: last.TS, ID: last.ID}
	}
}

// EventsHeld is how many of project's event rows of kind, of every kind
// when "", are from from to after, after's own row among them, and at or
// before to: the rows a reader that read up to after holds.
//
// A kind the writer keeps (keptkinds.go) is counted from memory.
func (w *Writer) EventsHeld(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (n int, err error) {
	if n, ok, err := w.keptHeld(ctx, project, kind, from, to, after); err != nil || ok {
		return n, err
	}
	w.kinds.eventReads.Add(1)
	err = w.s.db.QueryRowContext(ctx, `SELECT count(*) FROM events
		WHERE project = ? AND (? = '' OR kind = ?) AND "at" >= ? AND "at" <= ?
			AND ("at" < ? OR ("at" = ? AND id <= ?))`,
		project, kind, kind, from.UTC(), to.UTC(), after.At.UTC(), after.At.UTC(), after.ID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count %s's %s events: %w", project, kind, err)
	}
	return n, nil
}

// EventPage is one page of EventsOfKind: the rows after after, from the
// start when nil, up to spec.EventPageBytes, and whether more follow. No
// project is the machine's own events, which name none.
//
// A kind the writer keeps (keptkinds.go) is read from memory, as the rows
// would give it.
func (w *Writer) EventPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
	if page, more, ok, err := w.keptPage(ctx, project, kind, from, to, after); err != nil || ok {
		return page, more, err
	}
	return w.rowPage(ctx, project, kind, from, to, after)
}

// rowPage is EventPage read from the rows.
func (w *Writer) rowPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) (out []spec.SpoolEvent, more bool, err error) {
	w.kinds.eventReads.Add(1)
	var last spec.EventCursor
	if after != nil {
		last = *after
		// No row before the cursor's time is the page's. The scan itself leaves
		// rows out by a plain bound on "at"; the cursor's OR below is asked
		// after it, of every row of each block the scan read.
		if last.At.After(from) {
			from = last.At
		}
	}
	of := "project = ?"
	if project == "" {
		of = "coalesce(project, '') = ?"
	}
	// The page's rows are picked by their keys, then read: a window over the
	// wide columns holds every row of the range to pick them.
	rows, err := w.s.db.QueryContext(ctx, `SELECT id, "at", machine, agent, session_id, kind, src, native,
		fields::VARCHAR, data_digest FROM events WHERE rowid IN (SELECT rowid FROM events
			WHERE `+of+` AND (? = '' OR kind = ?) AND "at" >= ? AND "at" <= ?
				AND (? OR "at" > ? OR ("at" = ? AND id > ?))
			QUALIFY row_number() OVER (ORDER BY "at", id) <= ?)
		ORDER BY "at", id`,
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
		line, err := lineSize(e, fields.String)
		if err != nil {
			return nil, false, err
		}
		size += line + 1
		if len(out) == eventPageRows || len(out) > 0 && size > spec.EventPageBytes {
			return out, true, nil
		}
		out = append(out, e)
	}
	return out, false, rows.Err()
}

// lineSize is how many bytes e takes as the door answers it, fields the text
// its row holds of its data. That text is json.Marshal's own (eventFields), so
// its length is the data's, and only the rest of e is encoded to be counted:
// the data is most of a row, and a page holds up to eventPageRows of them.
func lineSize(e spec.SpoolEvent, fields string) (int, error) {
	n := 0
	if len(e.Data) > 0 {
		n = len(`,"data":`) + len(fields)
	}
	e.Data = nil
	b, err := json.Marshal(e)
	if err != nil {
		return 0, fmt.Errorf("the size of the event %s: %w", e.ID, err)
	}
	return n + len(b), nil
}

var _ spec.MachineEventSums = (*Writer)(nil)

// machineSums is MachineEventSums' query: its arguments the kind, whether
// it is a family, the kind, whether a family, the kind, from and to.
func machineSums() string {
	return `SELECT e.kind, coalesce(e.fields->>'adapter', ''), coalesce(e.fields->>'op', ''),
		coalesce(e.fields->>'outcome', ''), coalesce(e.fields->>'reason', ''), sum(coalesce(try_cast(e.fields->>'count' AS BIGINT), 1)),
		max(coalesce(make_timestamp(try_cast(e.fields->>'latest_us' AS BIGINT)) AT TIME ZONE 'UTC', e."at")) FROM events e
		WHERE e.project IS NULL AND (? = '' OR (? AND starts_with(e.kind, ?)) OR (NOT ? AND e.kind = ?))
		AND e."at" >= ? AND e."at" <= ? AND NOT ` + rolledUp() + `
		GROUP BY 1, 2, 3, 4, 5 ORDER BY 7 DESC, 1, 2, 3, 4, 5`
}

// MachineEventSums are the sums of the machine's events, those of no
// project, of kind as spec.KindAsked reads it, from from to to, inclusive:
// a count (a sum event holds the calls it counts in its data's count) and the latest time for each kind and the adapter, op, outcome
// and reason its data names, latest first. The database adds them up, so
// the answer is as long as the kinds of call, not the calls. A day of calls
// the edge sweep rolled up is read from its rollup, its latest call's time
// the one the rollup keeps, and its rows not yet deleted are left out: the
// sweep's roll-up and its deletes are separate transactions, and a read
// between them counts each call once.
func (w *Writer) MachineEventSums(ctx context.Context, kind string, from, to time.Time) (out []spec.EventSum, err error) {
	prefix, family := spec.KindFamily(kind)
	if family {
		kind = prefix
	}
	rows, err := w.s.db.QueryContext(ctx, machineSums(), kind, family, kind, family, kind, from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("sum the machine's %s events: %w", kind, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var s spec.EventSum
		var outcome string
		var n int64
		if err := rows.Scan(&s.Kind, &s.Adapter, &s.Op, &outcome, &s.Reason, &n, &s.Latest); err != nil {
			return nil, fmt.Errorf("sum the machine's %s events: %w", kind, err)
		}
		s.Outcome, s.Count, s.Latest = spec.Outcome(outcome), int(n), s.Latest.UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}
