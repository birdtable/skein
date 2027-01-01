package spec

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// UpkeepSettings are how one database is kept in shape, one row of the
// record's upkeep_settings: what its sweep keeps (Sweep, but for
// NoteKeepDays, which is the notes' files' and not a database's) and, in the
// machine's row alone, the standing backup. The Engine writes them as it
// reads the settings files and upkeep reads them here, so what keeps the
// databases needs no file of a person's.
//
// Unread says why the files can't be read now, and then the values are the
// last ones read: nothing is deleted under them until the files read again.
type UpkeepSettings struct {
	Database string
	Sweep    SweepRule
	Backup   BackupSchedule
	SetAt    time.Time
	Unread   string
}

// MachineDatabaseName is what the machine's database is called among the
// databases.
const MachineDatabaseName = "machine"

// fleetDatabase is what a fleet's database's name begins with.
const fleetDatabase = "fleet-"

// DatabaseNameOf is what fleet's database is called among the databases, or
// the machine's where fleet is "".
func DatabaseNameOf(fleet string) string {
	if fleet == "" {
		return MachineDatabaseName
	}
	return fleetDatabase + fleet
}

// Same is whether s and o set the same and were read alike, whenever each
// was written.
func (s UpkeepSettings) Same(o UpkeepSettings) bool {
	s.SetAt = o.SetAt
	return s == o
}

// Check refuses settings the record would not keep, as ErrRefusedRow.
func (s UpkeepSettings) Check() error {
	r, b := s.Sweep, s.Backup
	fleet, isFleet := strings.CutPrefix(s.Database, fleetDatabase)
	switch {
	case s.Database != MachineDatabaseName && (!isFleet || fleet == ""):
		return fmt.Errorf("%w: %q names no database whose upkeep is set", ErrRefusedRow, s.Database)
	case s.SetAt.IsZero() || r.From == "":
		return fmt.Errorf("%w: the upkeep of %s says when it was set and which setting gave its keep_days", ErrRefusedRow, s.Database)
	case r.KeepDays < 0 || r.EdgeOKDays < 0 || r.EdgeFailedDays < 0 || r.MaxBytes < 0 || r.Every < time.Millisecond:
		return fmt.Errorf("%w: the upkeep of %s holds a count below 0 or no time between sweeps: %+v", ErrRefusedRow, s.Database, r)
	case r.NoteKeepDays != 0:
		return fmt.Errorf("%w: how long a note's file is kept is no setting of %s", ErrRefusedRow, s.Database)
	case b.Every < 0 || b.Keep < 0 || b != (BackupSchedule{}) && s.Database != MachineDatabaseName:
		return fmt.Errorf("%w: the backup schedule %+v does not go with %s", ErrRefusedRow, b, s.Database)
	}
	return nil
}

// ErrNoUpkeepSettings is a database whose settings no Engine has written
// yet: it is left as it is, never swept under a default.
var ErrNoUpkeepSettings = errors.New(EngineTitle + " has written no upkeep settings for it yet") //nolint:staticcheck // ST1005: it opens with a name

// ErrSettingsUnread is a database whose settings files can't be read now: it
// is left as it is, whatever its last settings were.
var ErrSettingsUnread = errors.New("its settings files can't be read")

// UpkeepSettingsRows are the databases' settings, a row a database, kept in
// the machine's database. PutUpkeepSettings writes over the row of s's
// database; UpkeepSettings is every row, by database.
type UpkeepSettingsRows interface { //nolint:iface // a port: database/store fills it, and the Engine's process and database/upkeep call it, outside spec
	PutUpkeepSettings(ctx context.Context, s UpkeepSettings) error
	UpkeepSettings(ctx context.Context) ([]UpkeepSettings, error)
}
