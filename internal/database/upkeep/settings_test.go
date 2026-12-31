package upkeep

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// settingsDB is a machine's database that keeps the settings.
type settingsDB struct{ contract.Kept }

func (*settingsDB) Close() error { return nil }

// settingsOf are acme's and the machine's settings, as an Engine writes them.
func settingsOf(at time.Time) (acme, machine spec.UpkeepSettings) {
	rule := spec.SweepRule{KeepDays: 30, From: "the default", Every: 24 * time.Hour}
	return spec.UpkeepSettings{Database: "fleet-acme", Sweep: rule, SetAt: at},
		spec.UpkeepSettings{Database: "machine", Sweep: rule, SetAt: at, Backup: spec.BackupSchedule{To: "/b", Every: time.Hour, Keep: 7}}
}

// A database's rule and the standing backup are its row's; with no row, or
// one that says the files can't be read, there is neither, and the reason is
// named.
//
// What it costs when this fails: a database is swept at a default no one
// set, or under settings the files may no longer say.
func TestTheSettingsAreTheRowsAndNeverADefault(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := &settingsDB{}
	h := append(machineOf(db), fleetOf(nil)...)
	read := func(what string, want error) {
		t.Helper()
		rule, err := RuleIn(ctx, h, "acme")
		s, serr := ScheduleIn(ctx, h)
		if !errors.Is(err, want) || !errors.Is(serr, want) {
			t.Errorf("%s: %v and %v, want %v", what, err, serr, want)
		}
		if want != nil && (rule != (spec.SweepRule{}) || s != (spec.BackupSchedule{})) {
			t.Errorf("%s: refused, and still answered %+v and %+v", what, rule, s)
		}
		if want == nil && (rule.KeepDays != 30 || s.To != "/b") {
			t.Errorf("%s: %+v and %+v", what, rule, s)
		}
	}
	put := func(all ...spec.UpkeepSettings) {
		t.Helper()
		for _, s := range all {
			if err := db.PutUpkeepSettings(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
	}
	read("no row", spec.ErrNoUpkeepSettings)
	acme, machine := settingsOf(time.Now())
	put(acme, machine)
	read("a row each", nil)
	acme.Unread, machine.Unread = "line 3", "line 3"
	put(acme, machine)
	read("the files unread", spec.ErrSettingsUnread)
	db.Down = errors.New("gone")
	read("the rows unread", db.Down)
	if _, err := RuleIn(ctx, fleetOf(nil), "acme"); err == nil {
		t.Error("a rule was read with no machine's database open")
	}
}

// A fleet with no settings is not swept and that is said once; the round
// after its row is written sweeps it, and a reason that changes is said.
//
// What it costs when this fails: the settings come a minute late, and the
// fleet's old rows stay a whole sweep_every more.
func TestAFleetIsSweptTheRoundAfterItsSettingsCome(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 31, 6, 0, 0, 0, time.UTC)
	var lines []ledger.Line
	var cutoffs []time.Time
	var told []string
	db := &settingsDB{}
	k := &Keeper{Host: "box", Rule: RuleIn, Now: func() time.Time { return at },
		Say: func(format string, _ ...any) { told = append(told, format) }}
	h, last := append(machineOf(db), fleetOf(sweptDB{lines: &lines, cutoffs: &cutoffs})...), map[string]time.Time{}
	round := func(sweeps, said int) {
		t.Helper()
		k.sweepAll(t.Context(), h, last)
		at = at.Add(time.Minute)
		if len(cutoffs) != sweeps || len(told) != said {
			t.Fatalf("swept %d times and said %q, want %d and %d", len(cutoffs), told, sweeps, said)
		}
	}
	round(0, 1)
	round(0, 1)
	acme, _ := settingsOf(at)
	acme.Unread = "line 3"
	if err := db.PutUpkeepSettings(t.Context(), acme); err != nil {
		t.Fatal(err)
	}
	round(0, 2)
	acme.Unread = ""
	if err := db.PutUpkeepSettings(t.Context(), acme); err != nil {
		t.Fatal(err)
	}
	round(1, 2)
	round(1, 2)
	if !strings.Contains(told[0], "is not swept") {
		t.Errorf("said %q", told)
	}
}
