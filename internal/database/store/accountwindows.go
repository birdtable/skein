//go:build cgo

package store

// Each account's usage windows, account_windows, written by the machine
// database's one writer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.MachineAccounts = (*Writer)(nil)

// accountWindowsName is the table a step after the first makes.
const accountWindowsName = "account_windows"

// ShowAccountWindows is spec.MachineAccounts', in one transaction: it writes
// and removes only what rows says otherwise.
func (w *Writer) ShowAccountWindows(ctx context.Context, machine string, rows []spec.AccountWindow) error {
	if err := spec.CheckAccountWindows(machine, rows); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		had, err := accountRows(tx.QueryContext(ctx, accountWindowsRead, machine))
		if err != nil {
			return fmt.Errorf("read %s's account windows: %w", machine, err)
		}
		was := map[[2]string]spec.AccountWindow{}
		for _, r := range had {
			r.Machine = machine
			was[[2]string{r.Account, r.Window}] = r
		}
		for _, r := range rows {
			key := [2]string{r.Account, r.Window}
			old, kept := was[key]
			delete(was, key)
			if kept && old.Same(r) {
				continue
			}
			if err := putAccountRow(ctx, tx, r); err != nil {
				return fmt.Errorf("write %s's account %s: %w", machine, r.Account, refusedRow(err))
			}
			mark(ctx, spec.Moved{Table: accountWindowsName})
		}
		for key := range was {
			if _, err := tx.ExecContext(ctx, `DELETE FROM account_windows WHERE machine = ? AND account = ? AND limit_window = ?`,
				machine, key[0], key[1]); err != nil {
				return fmt.Errorf("remove %s's account %s: %w", machine, key[0], err)
			}
			mark(ctx, spec.Moved{Table: accountWindowsName})
		}
		return nil
	})
}

func putAccountRow(ctx context.Context, tx *sql.Tx, r spec.AccountWindow) error {
	var reset, read sql.NullTime
	if r.ResetsAt != nil {
		reset = sql.NullTime{Time: r.ResetsAt.UTC(), Valid: true}
	}
	if !r.ReadSince.IsZero() {
		read = sql.NullTime{Time: r.ReadSince.UTC(), Valid: true}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO account_windows
		(machine, account, limit_window, used_pct, resets_at, since, read_since, unread)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (machine, account, limit_window) DO UPDATE SET used_pct = excluded.used_pct,
		resets_at = excluded.resets_at, since = excluded.since, read_since = excluded.read_since,
		unread = excluded.unread`,
		r.Machine, r.Account, r.Window, r.UsedPct, reset, r.Since.UTC(), read, null(r.Unread))
	return err
}

// accountWindowsRead is a machine's rows, each account's own first.
const accountWindowsRead = `SELECT account, limit_window, used_pct, resets_at, since, read_since, unread
	FROM account_windows WHERE machine = ? ORDER BY account, limit_window`

// AccountWindows is spec.MachineAccounts', what has committed.
func (w *Writer) AccountWindows(ctx context.Context, machine string) ([]spec.AccountWindow, error) {
	out, err := accountRows(w.s.db.QueryContext(ctx, accountWindowsRead, machine))
	if err != nil {
		return nil, fmt.Errorf("read %s's account windows: %w", machine, err)
	}
	for i := range out {
		out[i].Machine = machine
	}
	return out, nil
}

func accountRows(rows *sql.Rows, failed error) (out []spec.AccountWindow, err error) {
	if failed != nil {
		return nil, failed
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var r spec.AccountWindow
		var used sql.NullFloat64
		var reset, read sql.NullTime
		var unread sql.NullString
		if err := rows.Scan(&r.Account, &r.Window, &used, &reset, &r.Since, &read, &unread); err != nil {
			return nil, err
		}
		if used.Valid {
			r.UsedPct = &used.Float64
		}
		if reset.Valid {
			at := reset.Time.UTC()
			r.ResetsAt = &at
		}
		if read.Valid {
			r.ReadSince = read.Time.UTC()
		}
		r.Since, r.Unread = r.Since.UTC(), unread.String
		out = append(out, r)
	}
	return out, rows.Err()
}
