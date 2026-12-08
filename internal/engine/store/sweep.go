//go:build cgo

package store

// The sweep: a database's detail (schema/record's class detail) aged out at
// a cut-off, table by table, the facts and the chain never touched.

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Sweeper = (*Writer)(nil)

// An ageOut is one detail table's: the column its rows are dated by, and the
// rows of it a kept row names, which it keeps (keeps, a condition on the
// table's row where every table it reads is held).
type ageOut struct {
	table, at string
	needs     []string
	keeps     func(has func(string) bool) string
}

// done is a row of table whose session's detail may go: its session's total
// is written, or it has no session.
func done(table string) string {
	return fmt.Sprintf(`(%[1]s.session_id IS NULL OR %[1]s.session_id = '' OR %[1]s.session_id IN (SELECT session_id FROM session_totals))`, table)
}

// stepGoes is a step s that goes at cut-off ?1: old, of a done session, and
// named by no decision.
func stepGoes(has func(string) bool) string {
	cond := `s.started_at < $1 AND ` + done("s")
	if has("decisions") {
		cond += ` AND s.id NOT IN (SELECT step_id FROM decisions WHERE step_id IS NOT NULL)`
	}
	return cond
}

// stepFree is a step s no remaining row of the detail names.
func stepFree(has func(string) bool) string {
	var conds []string
	for _, t := range []string{"events", "tool_calls", "api_calls"} {
		if has(t) {
			conds = append(conds, fmt.Sprintf(`NOT EXISTS (SELECT 1 FROM %[1]s x WHERE x.step_id = s.id)`, t))
		}
	}
	if len(conds) == 0 {
		return "TRUE"
	}
	return strings.Join(conds, " AND ")
}

// sweeps are the detail tables in the order they are swept: a row before
// the rows it names, so what a deleted row named can go after it.
func sweeps() []ageOut {
	none := func(func(string) bool) string { return "TRUE" }
	return []ageOut{
		{table: "events", at: `"at"`, keeps: none},
		{table: "tool_calls", at: `"at"`, keeps: func(has func(string) bool) string {
			conds := []string{"TRUE"}
			if has("decisions") {
				conds = append(conds, `tool_calls.id NOT IN (SELECT tool_call_id FROM decisions WHERE tool_call_id IS NOT NULL)`)
			}
			if has("messages") {
				conds = append(conds, `tool_calls.id NOT IN (SELECT action_id FROM messages WHERE action_id IS NOT NULL)`)
			}
			if has("steps") {
				conds = append(conds, `NOT EXISTS (SELECT 1 FROM steps s WHERE s.from_action_id = tool_calls.id AND NOT (`+stepGoes(has)+`))`)
			}
			return strings.Join(conds, " AND ")
		}},
		{table: "api_calls", at: `"at"`, keeps: func(has func(string) bool) string {
			if !has("tool_calls") {
				return "TRUE"
			}
			return `api_calls.id NOT IN (SELECT api_call_id FROM tool_calls WHERE api_call_id IS NOT NULL)`
		}},
		{table: "cost_lines", needs: []string{"steps"}},
		{table: "steps", at: "started_at", keeps: func(has func(string) bool) string {
			return `steps.id IN (SELECT s.id FROM steps s WHERE ` + stepGoes(has) + ` AND ` + stepFree(has) + `)`
		}},
	}
}

// Sweep deletes, in one transaction, each detail table's rows dated before
// cutoff whose session's total is written or that have no session, keeping
// a row a kept row names, and counts the old rows kept for a session with
// no total yet; then it checkpoints, so the file gives the space back. A
// table the database does not hold is not swept and not told.
func (w *Writer) Sweep(ctx context.Context, cutoff time.Time) ([]spec.Swept, error) {
	cutoff = cutoff.UTC()
	var out []spec.Swept
	err := w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		out = nil
		held, err := tables(ctx, tx)
		if err != nil {
			return err
		}
		has := func(t string) bool { return held[t] }
		if !has("session_totals") {
			return nil // no session is done, so no detail goes
		}
		for _, sw := range sweeps() {
			if !has(sw.table) || !all(has, sw.needs) {
				continue
			}
			s, err := sw.run(ctx, tx, has, cutoff)
			if err != nil {
				return fmt.Errorf("sweep %s: %w", sw.table, err)
			}
			out = append(out, s)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := w.s.db.ExecContext(ctx, `CHECKPOINT`); err != nil {
		return out, fmt.Errorf("checkpoint after the sweep: %w", err)
	}
	return out, nil
}

// run is sw's delete at cutoff, and its count of rows kept waiting.
func (sw ageOut) run(ctx context.Context, tx *sql.Tx, has func(string) bool, cutoff time.Time) (spec.Swept, error) {
	s := spec.Swept{Table: sw.table, Cutoff: cutoff}
	if sw.table == "cost_lines" {
		// a step's cost lines go with it: they have no session or date of
		// their own
		res, err := tx.ExecContext(ctx, `DELETE FROM cost_lines WHERE step_id IN (SELECT s.id FROM steps s WHERE `+
			stepGoes(has)+` AND `+stepFree(has)+`)`, cutoff)
		if err != nil {
			return s, err
		}
		s.Deleted, err = res.RowsAffected()
		return s, err
	}
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s < $1 AND NOT %s`, sw.table, sw.at, done(sw.table)),
		cutoff).Scan(&s.Waiting); err != nil {
		return s, err
	}
	res, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE %s < $1 AND %s AND %s`, sw.table, sw.at, done(sw.table), sw.keeps(has)), cutoff)
	if err != nil {
		return s, err
	}
	s.Deleted, err = res.RowsAffected()
	return s, err
}

// all is whether has holds every one of names.
func all(has func(string) bool, names []string) bool {
	for _, n := range names {
		if !has(n) {
			return false
		}
	}
	return true
}

// tables are the tables of the database's main schema, by name.
func tables(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'main' AND table_type = 'BASE TABLE'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	held := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		held[n] = true
	}
	return held, rows.Err()
}

var _ spec.NoteKeeper = (*Writer)(nil)

// NoteNeeded is whether a note of the inbox names path and is not taken, or
// was taken at or after since: a long note's file it points at is kept
// until then.
func (w *Writer) NoteNeeded(ctx context.Context, path string, since time.Time) (bool, error) {
	var n int
	err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FROM inbox WHERE strpos("text", $1) > 0 AND (taken_at IS NULL OR taken_at >= $2)`,
		path, since.UTC()).Scan(&n)
	return n > 0, err
}
