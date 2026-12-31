package contract

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// UpkeepSettingsRows checks spec.UpkeepSettingsRows: a database has one row,
// written over by the next, the rows come back by database, why the files
// can't be read is kept beside the last values, and settings the record
// would not keep are ErrRefusedRow and change nothing.
func UpkeepSettingsRows(t *testing.T, factory func(*testing.T) spec.UpkeepSettingsRows) {
	t.Helper()
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 31, 6, 0, 0, 0, time.UTC)
	held := func(want ...spec.UpkeepSettings) {
		t.Helper()
		got, err := r.UpkeepSettings(ctx)
		if err != nil || !slices.EqualFunc(got, want, func(a, b spec.UpkeepSettings) bool { return a.Same(b) && a.SetAt.Equal(b.SetAt) }) {
			t.Errorf("the settings are %+v (%v), want %+v", got, err, want)
		}
	}
	held()
	machine := spec.UpkeepSettings{
		Database: sizedMachine, SetAt: at,
		Sweep:  spec.SweepRule{KeepDays: 30, From: "the default", Every: 24 * time.Hour, EdgeOKDays: 7, EdgeFailedDays: 30, MaxBytes: 1 << 40},
		Backup: spec.BackupSchedule{To: "/b", Every: 6 * time.Hour, Keep: 7},
	}
	fleet := spec.UpkeepSettings{
		Database: sizedFleet, SetAt: at,
		Sweep: spec.SweepRule{KeepDays: 90, From: "skein.toml [record] keep_days", Config: "abc", Every: 1500 * time.Millisecond},
	}
	unread := fleet
	unread.Unread, unread.SetAt = "line 3: no such key", at.Add(time.Minute)
	for _, s := range []spec.UpkeepSettings{machine, fleet} {
		if err := r.PutUpkeepSettings(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	held(fleet, machine)
	if err := r.PutUpkeepSettings(ctx, unread); err != nil {
		t.Fatal(err)
	}
	held(unread, machine)
	if err := r.PutUpkeepSettings(ctx, fleet); err != nil {
		t.Fatal(err)
	}
	held(fleet, machine)
	for what, spoil := range map[string]func(*spec.UpkeepSettings){
		"a fleet's row with a backup": func(s *spec.UpkeepSettings) { s.Backup = machine.Backup },
		"a database of no known name": func(s *spec.UpkeepSettings) { s.Database = elsewhere },
		"no time it was set":          func(s *spec.UpkeepSettings) { s.SetAt = time.Time{} },
		"no time between sweeps":      func(s *spec.UpkeepSettings) { s.Sweep.Every = 0 },
		"the notes' days":             func(s *spec.UpkeepSettings) { s.Sweep.NoteKeepDays = 7 },
	} {
		bad := fleet
		spoil(&bad)
		if err := r.PutUpkeepSettings(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("%s: %v, want ErrRefusedRow", what, err)
		}
	}
	held(fleet, machine)
}

// PutUpkeepSettings is spec.UpkeepSettingsRows'.
func (k *Kept) PutUpkeepSettings(_ context.Context, s spec.UpkeepSettings) error {
	if err := errors.Join(k.Down, s.Check()); err != nil {
		return err
	}
	k.upkeep = append(slices.DeleteFunc(k.upkeep, func(o spec.UpkeepSettings) bool { return o.Database == s.Database }), s)
	slices.SortFunc(k.upkeep, func(a, b spec.UpkeepSettings) int { return strings.Compare(a.Database, b.Database) })
	return nil
}

// UpkeepSettings is spec.UpkeepSettingsRows'.
func (k *Kept) UpkeepSettings(context.Context) ([]spec.UpkeepSettings, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	return slices.Clone(k.upkeep), nil
}
