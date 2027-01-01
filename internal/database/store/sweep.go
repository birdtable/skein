//go:build cgo

package store

// The sweep: a database's detail (schema/record's class detail) aged out at
// a cut-off, table by table, then the large content no row names any more,
// the facts and the chain never touched.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Sweeper = (*Writer)(nil)

// The detail tables the sweep names more than once, its always-true
// condition, and the column most of them are dated by.
const (
	toolCallsTable = "tool_calls"
	apiCallsTable  = "api_calls"
	stepsTable     = "steps"
	costLinesTable = "cost_lines"
	contentTable   = "content"
	ledgerTable    = "ledger"
	sqlTrue        = "TRUE"
	atColumn       = `"at"`
)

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
	for _, t := range []string{eventsTable, toolCallsTable, apiCallsTable} {
		if has(t) {
			conds = append(conds, fmt.Sprintf(`NOT EXISTS (SELECT 1 FROM %[1]s x WHERE x.step_id = s.id)`, t))
		}
	}
	if len(conds) == 0 {
		return sqlTrue
	}
	return strings.Join(conds, " AND ")
}

// sweeps are the detail tables in the order they are swept: a row before
// the rows it names, so what a deleted row named can go after it.
func sweeps() []ageOut {
	return []ageOut{
		{table: eventsTable, at: atColumn, keeps: func(func(string) bool) string {
			return `events.src <> '` + edgeDaySrc + `'` // a day's rollup of the edges is kept for good
		}},
		{table: toolCallsTable, at: atColumn, keeps: func(has func(string) bool) string {
			conds := []string{sqlTrue}
			if has("decisions") {
				conds = append(conds, `tool_calls.id NOT IN (SELECT tool_call_id FROM decisions WHERE tool_call_id IS NOT NULL)`)
			}
			if has("messages") {
				conds = append(conds, `tool_calls.id NOT IN (SELECT action_id FROM messages WHERE action_id IS NOT NULL)`)
			}
			if has(stepsTable) {
				conds = append(conds, `NOT EXISTS (SELECT 1 FROM steps s WHERE s.from_action_id = tool_calls.id AND NOT (`+stepGoes(has)+`))`)
			}
			return strings.Join(conds, " AND ")
		}},
		{table: apiCallsTable, at: atColumn, keeps: func(has func(string) bool) string {
			if !has(toolCallsTable) {
				return sqlTrue
			}
			return `api_calls.id NOT IN (SELECT api_call_id FROM tool_calls WHERE api_call_id IS NOT NULL)`
		}},
		{table: costLinesTable, needs: []string{stepsTable}},
		{table: stepsTable, at: "started_at", keeps: func(has func(string) bool) string {
			return `steps.id IN (SELECT s.id FROM steps s WHERE ` + stepGoes(has) + ` AND ` + stepFree(has) + `)`
		}},
	}
}

// sweepChunk is the most rows one job of the sweep deletes, and contentChunk
// the most pieces of large content: a request that comes meanwhile waits for
// that one job, and has to answer within the hook's 300 ms on a slow machine
// too. A row costs the same in a small job, since the time goes to the commit,
// which takes each row out of the table's keys; finding the rows costs each
// job a little more. Of 90,000 rows a table, on a busy Mac, 1,000 took 32 to
// 69 ms and 250 took 9 to 25; 10,000 pieces of content took 77 to 86 and 2,500
// took 24 to 42. On a slow hosted runner a request waited 328 to 363 ms behind
// 1,000 rows.
const (
	sweepChunk   = 250
	contentChunk = 2_500
)

// Sweep deletes each detail table's rows dated before cutoff whose
// session's total is written or that have no session, keeping a row a kept
// row names, and counts the old rows kept for a session with no total yet;
// then the large content no event and no ledger line names; then it
// checkpoints when rows went, so the file gives the space back. A
// table the database does not hold is not swept and not told.
//
// It is the intake's: each table goes in jobs of sweepChunk rows, each in
// a transaction of its own and below every request (queueIntake), so no
// request waits behind a table's delete. A table is swept in the order
// sweeps() gives, so a stop between two chunks leaves what the next sweep
// finishes.
func (w *Writer) Sweep(ctx context.Context, cutoff time.Time) (_ []spec.Swept, err error) {
	end := w.s.hot.whole(w.s.db)
	defer func() { err = errors.Join(err, end(ctx)) }()
	cutoff = cutoff.UTC()
	var held map[string]bool
	if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
		held, err = tables(ctx, tx)
		return err
	}); err != nil {
		return nil, err
	}
	if !held["session_totals"] {
		return nil, nil // no session is done, so no detail goes
	}
	has := func(t string) bool { return held[t] }
	var out []spec.Swept
	var deleted int64
	for _, sw := range sweeps() {
		if !has(sw.table) || !all(has, sw.needs) {
			continue
		}
		s, err := w.sweepTable(ctx, sw, has, cutoff)
		if err != nil {
			return nil, fmt.Errorf("sweep %s: %w", sw.table, err)
		}
		deleted += s.Deleted
		out = append(out, s)
	}
	if has(contentTable) {
		s, err := w.sweepContent(ctx, has, cutoff)
		if err != nil {
			return nil, fmt.Errorf("sweep %s: %w", contentTable, err)
		}
		deleted += s.Deleted
		out = append(out, s)
	}
	if deleted == 0 {
		return out, nil
	}
	if _, err := w.s.db.ExecContext(ctx, `CHECKPOINT`); err != nil {
		return out, fmt.Errorf("checkpoint after the sweep: %w", err)
	}
	return out, nil
}

// sweepTable is sw's table swept at cutoff, a job of the intake a chunk.
func (w *Writer) sweepTable(ctx context.Context, sw ageOut, has func(string) bool, cutoff time.Time) (spec.Swept, error) {
	s := spec.Swept{Table: sw.table, Cutoff: cutoff}
	if sw.table != costLinesTable {
		// The job scans into waiting, not into s: queueIntake returns ctx's
		// error while the writer may still run the job, and the writer's
		// goroutine must not write what this one returns.
		var waiting int64
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s < $1 AND NOT %s`, sw.table, sw.at, done(sw.table)),
				cutoff).Scan(&waiting)
		}); err != nil {
			return s, err
		}
		s.Waiting = waiting
	}
	for {
		var n int64
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
			n, err = sw.runChunk(ctx, tx, has, cutoff, sweepChunk)
			return err
		}); err != nil {
			return s, err
		}
		s.Deleted += n
		if n < sweepChunk {
			return s, nil
		}
	}
}

// unnamed is a row c of content that no row of a held table names: an
// event's data or a ledger line's payload. It is FALSE where neither table
// is held, so a database whose namers can't be read keeps its content.
func unnamed(has func(string) bool) string {
	var conds []string
	if has(eventsTable) {
		conds = append(conds, `NOT EXISTS (SELECT 1 FROM events e WHERE e.data_digest = c.digest)`)
	}
	if has(ledgerTable) {
		conds = append(conds, `NOT EXISTS (SELECT 1 FROM ledger l WHERE l.payload_digest = unhex(c.digest))`)
	}
	if len(conds) == 0 {
		return "FALSE"
	}
	return strings.Join(conds, " AND ")
}

// sweepContent deletes the content no remaining row names, a job of the
// intake a chunk, as sweepTable does. A payload has no date of its own: it
// goes once the events that named it went, at cutoff, and its line names
// that cut-off. Without this a swept event's payload, the bulk of a fleet's
// file, stayed for good, and neither keep_days nor the size limit shrank
// the file.
func (w *Writer) sweepContent(ctx context.Context, has func(string) bool, cutoff time.Time) (spec.Swept, error) {
	s := spec.Swept{Table: contentTable, Cutoff: cutoff}
	for {
		var n int64
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
			n, err = dropContent(ctx, tx, unnamed(has))
			return err
		}); err != nil {
			return s, err
		}
		s.Deleted += n
		if n < contentChunk {
			return s, nil
		}
	}
}

// runChunk is sw's delete at cutoff of at most limit rows, and how many went.
func (sw ageOut) runChunk(ctx context.Context, tx *sql.Tx, has func(string) bool, cutoff time.Time, limit int) (int64, error) {
	var q string
	if sw.table == costLinesTable {
		// a step's cost lines go with it: they have no session or date of
		// their own
		q = fmt.Sprintf(`DELETE FROM cost_lines WHERE rowid IN (SELECT c.rowid FROM cost_lines c WHERE c.step_id IN (SELECT s.id FROM steps s WHERE %s AND %s) LIMIT %d)`,
			stepGoes(has), stepFree(has), limit)
	} else {
		q = fmt.Sprintf(`DELETE FROM %[1]s WHERE rowid IN (SELECT rowid FROM %[1]s WHERE %[2]s < $1 AND %[3]s AND %[4]s LIMIT %[5]d)`,
			sw.table, sw.at, done(sw.table), sw.keeps(has), limit)
	}
	return affected(tx.ExecContext(ctx, q, cutoff))
}

// affected is how many rows a statement changed, given what its Exec gave.
func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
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
func tables(ctx context.Context, tx *sql.Tx) (held map[string]bool, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'main' AND table_type = 'BASE TABLE'`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	held = map[string]bool{}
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
