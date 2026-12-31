package upkeep

// The settings upkeep works under, read from the rows skein-engine writes
// into the machine's database, so upkeep reads no file of a person's.

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// RuleIn is the rule of fleet's database, or the machine's for "", in the
// settings of the machine's database among open: Keeper.Rule. One with no
// settings yet is spec.ErrNoUpkeepSettings and one whose files can't be read
// spec.ErrSettingsUnread, never a default.
func RuleIn(ctx context.Context, open []spec.HeldDatabase, fleet string) (spec.SweepRule, error) {
	s, err := settingsIn(ctx, open, spec.DatabaseNameOf(fleet))
	return s.Sweep, err
}

// ScheduleIn is the standing backup in the same settings, refused as RuleIn
// refuses: Keeper.Schedule.
func ScheduleIn(ctx context.Context, open []spec.HeldDatabase) (spec.BackupSchedule, error) {
	s, err := settingsIn(ctx, open, spec.MachineDatabaseName)
	return s.Backup, err
}

// settingsIn is the settings of the database name.
func settingsIn(ctx context.Context, open []spec.HeldDatabase, name string) (spec.UpkeepSettings, error) {
	for _, h := range open {
		if h.Fleet != machineKey {
			continue
		}
		rows, ok := h.DB.(spec.UpkeepSettingsRows)
		if !ok {
			break
		}
		all, err := rows.UpkeepSettings(ctx)
		if err != nil {
			return spec.UpkeepSettings{}, err
		}
		for _, s := range all {
			switch {
			case s.Database != name:
			case s.Unread != "":
				return spec.UpkeepSettings{}, fmt.Errorf("%w: %s", spec.ErrSettingsUnread, s.Unread)
			default:
				return s, nil
			}
		}
		return spec.UpkeepSettings{}, spec.ErrNoUpkeepSettings
	}
	return spec.UpkeepSettings{}, errors.New("no machine's database that keeps the settings is open")
}
