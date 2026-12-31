//go:build cgo

package store

// engine_fleets, the fleets handed to the machine's Engine: a row each,
// written by the machine database's one writer as the Engine owns a fleet
// and lets it go, and read whole as a new Engine owns them again.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// FleetList is the machine database's list of the fleets handed to its
// Engine, as spec.FleetList.
func (w *Writer) FleetList() spec.FleetList { return engineFleets{w: w} }

// engineFleets is FleetList's list.
type engineFleets struct{ w *Writer }

var _ spec.FleetList = engineFleets{}

// Read is spec.FleetList's, read from the database directly, by name.
func (l engineFleets) Read(ctx context.Context) (out []spec.Fleet, err error) {
	rows, err := l.w.s.db.QueryContext(ctx, `SELECT name, roster, CAST(env AS VARCHAR) FROM engine_fleets ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("read the fleets handed to the Engine: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var f spec.Fleet
		var env string
		if err := rows.Scan(&f.Name, &f.File, &env); err != nil {
			return nil, fmt.Errorf("read the fleets handed to the Engine: %w", err)
		}
		if err := json.Unmarshal([]byte(env), &f.Env); err != nil {
			return nil, fmt.Errorf("the environment of %s, handed to the Engine: %w", f.Name, err)
		}
		if len(f.Env) == 0 {
			f.Env = nil
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Hand is spec.FleetList's.
func (l engineFleets) Hand(ctx context.Context, f spec.Fleet) (bool, error) {
	return l.w.HandFleet(ctx, f)
}

// Take is spec.FleetList's.
func (l engineFleets) Take(ctx context.Context, name string) (bool, error) {
	return l.w.TakeFleet(ctx, name)
}

// HandFleet is spec.FleetList's Hand: f's row, in place of the one of its
// name, and whether it changed. A fleet with no name or a roster that is not a
// full path is refused before the transaction.
func (w *Writer) HandFleet(ctx context.Context, f spec.Fleet) (bool, error) {
	if f.Name == "" || !filepath.IsAbs(f.File) {
		return false, fmt.Errorf("%w: a fleet is handed by its name and its roster's full path, not %q and %q", spec.ErrRefusedRow, f.Name, f.File)
	}
	env := f.Env
	if env == nil {
		env = map[string]string{}
	}
	b, err := json.Marshal(env)
	if err != nil {
		return false, err
	}
	changed := false
	err = w.queueAnswered(ctx, "", &changed, func(ctx context.Context, tx *sql.Tx) error {
		var file, have string
		switch err := tx.QueryRowContext(ctx, `SELECT roster, CAST(env AS VARCHAR) FROM engine_fleets WHERE name = ?`, f.Name).Scan(&file, &have); {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return fmt.Errorf("read %s's row of the fleets handed to the Engine: %w", f.Name, err)
		default:
			var was map[string]string
			if json.Unmarshal([]byte(have), &was) == nil && file == f.File && maps.Equal(was, env) {
				return nil
			}
		}
		changed = true
		_, err := tx.ExecContext(ctx, `INSERT INTO engine_fleets (name, roster, env, handed_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET roster = excluded.roster, env = excluded.env, handed_at = excluded.handed_at`,
			f.Name, f.File, string(b), time.Now().UTC())
		if err != nil {
			return fmt.Errorf("hand %s to the Engine: %w", f.Name, refusedRow(err))
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// TakeFleet is spec.FleetList's Take: the row of name gone, and whether there
// was one.
func (w *Writer) TakeFleet(ctx context.Context, name string) (bool, error) {
	return w.queueDropped(ctx, `DELETE FROM engine_fleets WHERE name = ?`, name, "take "+name+" off the Engine")
}
