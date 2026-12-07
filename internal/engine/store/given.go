//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.GivenCopies = (*Writer)(nil)

// A givenTable is one kind's statements: the row written over, the keys a
// project holds, and one row dropped by its key.
type givenTable struct {
	upsert, keys, drop string
	// width is how many columns the key holds after the project.
	width int
}

//nolint:gochecknoglobals // the statements, read only
var (
	givenConfig = givenTable{
		upsert: `INSERT INTO given_config (project, agent, config_version_id, effective, given_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project, agent) DO UPDATE SET config_version_id = excluded.config_version_id,
			effective = excluded.effective, given_at = excluded.given_at`,
		keys:  `SELECT agent FROM given_config WHERE project = ?`,
		drop:  `DELETE FROM given_config WHERE project = ? AND agent = ?`,
		width: 1,
	}
	givenLeases = givenTable{
		upsert: `INSERT INTO given_leases (project, scope_kind, scope, agent, given_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project, scope_kind, scope) DO UPDATE SET agent = excluded.agent, given_at = excluded.given_at`,
		keys:  `SELECT scope_kind, scope FROM given_leases WHERE project = ?`,
		drop:  `DELETE FROM given_leases WHERE project = ? AND scope_kind = ? AND scope = ?`,
		width: 2,
	}
	givenLimits = givenTable{
		upsert: `INSERT INTO given_limits (project, name, amount, given_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (project, name) DO UPDATE SET amount = excluded.amount, given_at = excluded.given_at`,
		keys:  `SELECT name FROM given_limits WHERE project = ?`,
		drop:  `DELETE FROM given_limits WHERE project = ? AND name = ?`,
		width: 1,
	}
	givenApprovals = givenTable{
		upsert: `INSERT INTO given_approvals (project, decision_id, outcome, bound_to, given_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project, decision_id) DO UPDATE SET outcome = excluded.outcome,
			bound_to = excluded.bound_to, given_at = excluded.given_at`,
		keys:  `SELECT decision_id FROM given_approvals WHERE project = ?`,
		drop:  `DELETE FROM given_approvals WHERE project = ? AND decision_id = ?`,
		width: 1,
	}
	givenScopes = givenTable{
		upsert: `INSERT INTO given_scopes (project, pattern, external_id, scope, given_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project, pattern, external_id) DO UPDATE SET scope = excluded.scope, given_at = excluded.given_at`,
		keys:  `SELECT pattern, external_id FROM given_scopes WHERE project = ?`,
		drop:  `DELETE FROM given_scopes WHERE project = ? AND pattern = ? AND external_id = ?`,
		width: 2,
	}
)

// PutGiven writes g's kinds for project in one transaction: each kind that
// is not nil replaces the rows held of it. A put that is not whole, or names
// no machine, is refused before the transaction (spec.Given's Check). Where
// the put changes what the fleet holds, the times it was given aside, the
// change is a line on machine's ledger chain in the same transaction
// (givenChanged); a put of what the fleet already holds adds none.
func (w *Writer) PutGiven(ctx context.Context, project, machine string, g spec.Given) error {
	if err := g.Check(project, machine); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		held, err := readGiven(ctx, tx, project)
		if err != nil {
			return err
		}
		for _, k := range givenKinds(g) {
			if k.rows == nil {
				continue
			}
			if err := k.table.replace(ctx, tx, project, k.rows); err != nil {
				return fmt.Errorf("put what %s was given: %w", project, err)
			}
		}
		e, changed := givenChanged(held, g)
		if !changed {
			return nil
		}
		e.Machine = machine
		return chainWrite(ctx, tx, project, e)
	})
}

// A givenKind is one kind's rows as its table's upsert takes them after
// the project, the key first; nil for a kind the put leaves.
type givenKind struct {
	table givenTable
	rows  [][]any
}

func givenKinds(g spec.Given) []givenKind {
	return []givenKind{
		{givenConfig, argsOf(g.Config, func(r spec.GivenConfig) []any {
			return []any{r.Agent, r.Version, string(r.Effective), r.At.UTC()}
		})},
		{givenLeases, argsOf(g.Leases, func(r spec.GivenLease) []any {
			return []any{r.ScopeKind, r.Scope, r.Agent, r.At.UTC()}
		})},
		{givenLimits, argsOf(g.Limits, func(r spec.GivenLimit) []any {
			return []any{r.Name, r.Amount, r.At.UTC()}
		})},
		{givenApprovals, argsOf(g.Approvals, func(r spec.GivenApproval) []any {
			return []any{r.Decision, r.Outcome, nullString(r.BoundTo), r.At.UTC()}
		})},
		{givenScopes, argsOf(g.Scopes, func(r spec.GivenScope) []any {
			return []any{r.Pattern, r.ExternalID, string(r.Scope), r.At.UTC()}
		})},
	}
}

// argsOf is each row's arguments, nil only when rows is.
func argsOf[R any](rows []R, args func(R) []any) [][]any {
	if rows == nil {
		return nil
	}
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, args(r))
	}
	return out
}

// replace leaves project holding rows and no others of t. It writes over a
// key that stays and drops only a key that goes, since DuckDB can refuse a
// key deleted and inserted again in one transaction.
func (t givenTable) replace(ctx context.Context, tx *sql.Tx, project string, rows [][]any) error {
	held, err := t.held(ctx, tx, project)
	if err != nil {
		return err
	}
	for _, key := range held {
		if slices.ContainsFunc(rows, func(r []any) bool { return sameKey(r, key) }) {
			continue
		}
		if _, err := tx.ExecContext(ctx, t.drop, append([]any{project}, key...)...); err != nil {
			return err
		}
	}
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, t.upsert, append([]any{project}, r...)...); err != nil {
			return err
		}
	}
	return nil
}

// sameKey is whether row's leading columns are key's.
func sameKey(row, key []any) bool { return slices.Equal(row[:len(key)], key) }

// held are the keys project holds in t.
func (t givenTable) held(ctx context.Context, tx *sql.Tx, project string) (out [][]any, err error) {
	err = eachRow(ctx, tx, t.keys, project, func(scan func(...any) error) error {
		parts := make([]string, t.width)
		into := make([]any, t.width)
		for i := range parts {
			into[i] = &parts[i]
		}
		if err := scan(into...); err != nil {
			return err
		}
		key := make([]any, t.width)
		for i, p := range parts {
			key[i] = p
		}
		out = append(out, key)
		return nil
	})
	return out, err
}

// eachRow hands row the scan of each row query answers for project.
func eachRow(ctx context.Context, tx *sql.Tx, query, project string, row func(scan func(...any) error) error) (err error) {
	rows, err := tx.QueryContext(ctx, query, project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// LastGiven is what project holds, read from the database directly in one
// transaction: what has committed, every kind as of the same moment.
func (w *Writer) LastGiven(ctx context.Context, project string) (out spec.Given, err error) {
	tx, err := w.s.db.BeginTx(ctx, nil)
	if err != nil {
		return spec.Given{}, fmt.Errorf("read what %s was given: %w", project, err)
	}
	defer func() { err = errors.Join(err, tx.Rollback()) }()
	return readGiven(ctx, tx, project)
}

// readGiven is what project holds as tx reads it, each kind in the order
// of its key, a kind with no rows nil.
func readGiven(ctx context.Context, tx *sql.Tx, project string) (out spec.Given, err error) {
	var errs [5]error
	out.Config, errs[0] = collect(ctx, tx, `SELECT agent, config_version_id, CAST(effective AS VARCHAR), given_at
		FROM given_config WHERE project = ? ORDER BY agent`, project, configRow)
	out.Leases, errs[1] = collect(ctx, tx, `SELECT scope_kind, scope, agent, given_at FROM given_leases
		WHERE project = ? ORDER BY scope_kind, scope`, project, leaseRow)
	out.Limits, errs[2] = collect(ctx, tx, `SELECT name, amount, given_at FROM given_limits
		WHERE project = ? ORDER BY name`, project, limitRow)
	out.Approvals, errs[3] = collect(ctx, tx, `SELECT decision_id, outcome, bound_to, given_at FROM given_approvals
		WHERE project = ? ORDER BY decision_id`, project, approvalRow)
	out.Scopes, errs[4] = collect(ctx, tx, `SELECT pattern, external_id, CAST(scope AS VARCHAR), given_at
		FROM given_scopes WHERE project = ? ORDER BY pattern, external_id`, project, scopeRow)
	if err := errors.Join(errs[:]...); err != nil {
		return spec.Given{}, fmt.Errorf("read what %s was given: %w", project, err)
	}
	return out, nil
}

// A scanner reads one row's columns, as rows.Scan does.
type scanner = func(...any) error

// collect is one(row) for each row query answers for project, none nil.
func collect[R any](ctx context.Context, tx *sql.Tx, query, project string, one func(scanner) (R, error)) (out []R, err error) {
	err = eachRow(ctx, tx, query, project, func(scan scanner) error {
		r, err := one(scan)
		out = append(out, r)
		return err
	})
	return out, err
}

func configRow(scan scanner) (r spec.GivenConfig, err error) {
	err = scan(&r.Agent, &r.Version, (*[]byte)(&r.Effective), &r.At)
	r.At = r.At.UTC()
	return r, err
}

func leaseRow(scan scanner) (r spec.GivenLease, err error) {
	err = scan(&r.ScopeKind, &r.Scope, &r.Agent, &r.At)
	r.At = r.At.UTC()
	return r, err
}

func limitRow(scan scanner) (r spec.GivenLimit, err error) {
	err = scan(&r.Name, &r.Amount, &r.At)
	r.At = r.At.UTC()
	return r, err
}

func approvalRow(scan scanner) (r spec.GivenApproval, err error) {
	var bound sql.NullString
	err = scan(&r.Decision, &r.Outcome, &bound, &r.At)
	r.BoundTo, r.At = bound.String, r.At.UTC()
	return r, err
}

func scopeRow(scan scanner) (r spec.GivenScope, err error) {
	err = scan(&r.Pattern, &r.ExternalID, (*[]byte)(&r.Scope), &r.At)
	r.At = r.At.UTC()
	return r, err
}
