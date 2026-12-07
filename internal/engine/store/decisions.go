//go:build cgo

package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// sourceHook is the kind of the source row a machine's hook decisions point
// at: they are decided here, not read from a file or a feed.
const sourceHook = "hook"

// sourcesTable is the record's sources, which every decision points into,
// as schema/ddl renders it for DuckDB, made only where it is missing. Its id
// is numbered by a sequence, so it is two statements, which recordTable
// refuses.
func sourcesTable() (string, error) {
	for _, t := range record.Tables() {
		if t.Name != "sources" {
			continue
		}
		s, err := ddl.Render(ddl.DuckDB, []record.Table{t})
		if err != nil {
			return "", err
		}
		return strings.NewReplacer("CREATE SEQUENCE ", "CREATE SEQUENCE IF NOT EXISTS ",
			"CREATE TABLE ", "CREATE TABLE IF NOT EXISTS ").Replace(s), nil
	}
	return "", errors.New("the record holds no table sources")
}

// PutDecision writes d as one row of the fleet's decisions, found by its id:
// the same question put again changes nothing. The row, its line on its
// machine's chain and, the first time, the machine's source it points at
// are written in one transaction. A decision with no id, project, machine
// or outcome is refused before it.
func (w *Writer) PutDecision(ctx context.Context, d spec.Decision) error {
	switch {
	case d.Project == "":
		return errNoProject
	case d.ID == "" || d.Machine == "" || d.Outcome == "":
		return fmt.Errorf("%w: a decision names its id, its machine and its outcome, and %q on %q ends %q", spec.ErrRefusedRow, d.ID, d.Machine, d.Outcome)
	case d.Asked.IsZero():
		return fmt.Errorf("%w: the decision %s has no time it was asked", spec.ErrRefusedRow, d.ID)
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var put int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM decisions WHERE id = ?`, d.ID).Scan(&put); err != nil || put > 0 {
			return err
		}
		source, err := hookSource(ctx, tx, d)
		if err != nil {
			return fmt.Errorf("the source of the decision %s: %w", d.ID, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO decisions
			(id, run_id, kind, "by", rule_key, hook_name, outcome, asked_at, decided_at, source_id)
			VALUES (?, ?, 'guard', 'skein', ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO NOTHING`,
			d.ID, null(d.Run), null(d.Rule), null(d.Hook), d.Outcome, d.Asked.UTC(), nullTime(d.Decided), source)
		if err != nil {
			return fmt.Errorf("put the decision %s: %w", d.ID, refusedRow(err))
		}
		return chainWrite(ctx, tx, d.Project, spec.LedgerEntry{Machine: d.Machine, At: cmp.Or(d.Decided, d.Asked),
			Action: spec.LedgerDecision, Reason: d.Outcome + " " + d.ID, Agent: d.Agent})
	})
}

// DenyDecision turns the allow in d's row into a deny: the answer was ready
// too late for its hook, which refused the call. The row and its deny line
// on its machine's chain, about d's agent at d.Decided, are written in one
// transaction, so the chain never holds only the allow. Any other row, and
// an id with none, is left as it is and adds no line.
func (w *Writer) DenyDecision(ctx context.Context, d spec.Decision) error {
	switch {
	case d.Project == "":
		return errNoProject
	case d.ID == "" || d.Machine == "":
		return fmt.Errorf("%w: a denied decision names its id and its machine, and %q on %q does not", spec.ErrRefusedRow, d.ID, d.Machine)
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var allowed int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM decisions WHERE id = ? AND outcome = ?`,
			d.ID, spec.DecisionAllow).Scan(&allowed); err != nil || allowed == 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE decisions SET outcome = ? WHERE id = ? AND outcome = ?`,
			spec.DecisionDeny, d.ID, spec.DecisionAllow); err != nil {
			return fmt.Errorf("deny the decision %s: %w", d.ID, err)
		}
		return chainWrite(ctx, tx, d.Project, spec.LedgerEntry{Machine: d.Machine, At: cmp.Or(d.Decided, d.Asked),
			Action: spec.LedgerDecision, Reason: spec.DecisionDeny + " " + d.ID, Agent: d.Agent})
	})
}

// hookSource is the id of the source row of d's machine's hook decisions,
// made where there is none.
func hookSource(ctx context.Context, tx *sql.Tx, d spec.Decision) (id int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT id FROM sources WHERE machine = ? AND kind = ?`, d.Machine, sourceHook).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO sources (machine, kind, first_read_at, last_read_at) VALUES (?, ?, ?, ?) RETURNING id`,
		d.Machine, sourceHook, d.Asked.UTC(), d.Asked.UTC()).Scan(&id)
	return id, err
}
