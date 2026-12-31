//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// upkeepSettingsTable is how each database is kept in shape, a row a
// database, in the machine's database.
const upkeepSettingsTable = "upkeep_settings"

var _ spec.UpkeepSettingsRows = (*Writer)(nil)

// PutUpkeepSettings is spec.UpkeepSettingsRows', on upkeep_settings: a
// fleet's row has no backup schedule, which is NULL there.
func (w *Writer) PutUpkeepSettings(ctx context.Context, s spec.UpkeepSettings) error {
	if err := s.Check(); err != nil {
		return err
	}
	r, machine := s.Sweep, s.Database == spec.MachineDatabaseName
	every := sql.NullInt64{Int64: s.Backup.Every.Milliseconds(), Valid: machine}
	keep := sql.NullInt64{Int64: int64(s.Backup.Keep), Valid: machine}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO upkeep_settings (database, keep_days, keep_from, keep_config, sweep_every_ms,
			edge_ok_days, edge_failed_days, max_bytes, backup_to, backup_every_ms, backup_keep, set_at, unread)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (database) DO UPDATE SET keep_days = excluded.keep_days, keep_from = excluded.keep_from,
			keep_config = excluded.keep_config, sweep_every_ms = excluded.sweep_every_ms, edge_ok_days = excluded.edge_ok_days,
			edge_failed_days = excluded.edge_failed_days, max_bytes = excluded.max_bytes, backup_to = excluded.backup_to,
			backup_every_ms = excluded.backup_every_ms, backup_keep = excluded.backup_keep, set_at = excluded.set_at, unread = excluded.unread`,
			s.Database, r.KeepDays, r.From, null(r.Config), r.Every.Milliseconds(), r.EdgeOKDays, r.EdgeFailedDays, r.MaxBytes,
			null(s.Backup.To), every, keep, s.SetAt.UTC(), null(s.Unread))
		if err != nil {
			return fmt.Errorf("record the upkeep settings of %s: %w", s.Database, refusedRow(err))
		}
		return nil
	})
}

// UpkeepSettings is spec.UpkeepSettingsRows', read from the database
// directly.
func (w *Writer) UpkeepSettings(ctx context.Context) (out []spec.UpkeepSettings, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT database, keep_days, keep_from, keep_config, sweep_every_ms, edge_ok_days,
		edge_failed_days, max_bytes, backup_to, backup_every_ms, backup_keep, set_at, unread FROM upkeep_settings ORDER BY database`)
	if err != nil {
		return nil, fmt.Errorf("read the upkeep settings: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var s spec.UpkeepSettings
		var config, to, unread sql.NullString
		var every int64
		var backupEvery, keep sql.NullInt64
		r := &s.Sweep
		if err := rows.Scan(&s.Database, &r.KeepDays, &r.From, &config, &every, &r.EdgeOKDays, &r.EdgeFailedDays, &r.MaxBytes,
			&to, &backupEvery, &keep, &s.SetAt, &unread); err != nil {
			return nil, fmt.Errorf("read the upkeep settings: %w", err)
		}
		r.Config, r.Every = config.String, time.Duration(every)*time.Millisecond
		s.Backup = spec.BackupSchedule{To: to.String, Every: time.Duration(backupEvery.Int64) * time.Millisecond, Keep: int(keep.Int64)}
		s.SetAt, s.Unread = s.SetAt.UTC(), unread.String
		out = append(out, s)
	}
	return out, rows.Err()
}
