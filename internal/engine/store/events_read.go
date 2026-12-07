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

var _ spec.MachineEventSums = (*Writer)(nil)

// MachineEventSums are the sums of the machine's events, those of no
// project, of kind as spec.KindAsked reads it, from from to to, inclusive:
// a count and the latest time for each kind and the adapter, op, outcome
// and reason its data names, latest first. The database adds them up, so
// the answer is as long as the kinds of call, not the calls.
func (w *Writer) MachineEventSums(ctx context.Context, kind string, from, to time.Time) (out []spec.EventSum, err error) {
	family := strings.HasSuffix(kind, ".")
	rows, err := w.s.db.QueryContext(ctx, `SELECT kind, coalesce(fields->>'adapter', ''), coalesce(fields->>'op', ''),
		coalesce(fields->>'outcome', ''), coalesce(fields->>'reason', ''), count(*), max("at") FROM events
		WHERE project IS NULL AND (? = '' OR (? AND starts_with(kind, ?)) OR (NOT ? AND kind = ?))
		AND "at" >= ? AND "at" <= ?
		GROUP BY 1, 2, 3, 4, 5 ORDER BY 7 DESC, 1, 2, 3, 4, 5`,
		kind, family, kind, family, kind, from.UTC(), to.UTC())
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
