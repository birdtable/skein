package process

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ruleOf is a rule that keeps days days, as the files give one.
func ruleOf(days int) spec.SweepRule {
	return spec.SweepRule{KeepDays: days, From: "the default", Every: 24 * time.Hour, NoteKeepDays: 7}
}

// rowsOf are the settings m keeps, by database.
func rowsOf(t *testing.T, m spec.UpkeepSettingsRows) map[string]spec.UpkeepSettings {
	t.Helper()
	all, err := m.UpkeepSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]spec.UpkeepSettings{}
	for _, s := range all {
		out[s.Database] = s
	}
	return out
}

// Each round holds the row of the machine's database and of each fleet's to
// the files: written where they differ and only there, put right when a
// restore brings an old one back, and with its values kept, and the reason
// beside them, while the files can't be read. With no row then, none is made
// up, and that is said once.
//
// What it costs when this fails: a database is swept under days nobody set,
// or a person's change to the settings never reaches it.
func TestTheSettingsRowsFollowTheFiles(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 31, 6, 0, 0, 0, time.UTC)
	m, o := &machineDB{}, &opened{}
	f := NewFleets(func() time.Time { return at })
	f.machine = m
	f.dbs["acme"], f.dbs["tidy"] = &fleetDB{}, &fleetDB{}
	days, unread := 30, map[string]error{"tidy": errors.New("tidy's line 3")}
	s := newSettler(f, Config{
		Say:   func(format string, _ ...any) { o.say(format) },
		Sweep: func(fleet string) (spec.SweepRule, error) { return ruleOf(days), unread[fleet] },
		Schedule: func() (spec.BackupSchedule, error) {
			return spec.BackupSchedule{To: "/b", Every: time.Hour, Keep: 7}, nil
		},
	}, func() time.Time { return at })
	round := func(what string, keep int, why string, set time.Time) {
		t.Helper()
		if !s.round(t.Context()) {
			t.Errorf("%s: the machine's row was not left right", what)
		}
		rows := rowsOf(t, m)
		if _, ok := rows["fleet-tidy"]; ok || len(rows) != 2 {
			t.Errorf("%s: the rows are %+v, want the machine's and acme's", what, rows)
		}
		if r := rows["fleet-acme"]; r.Sweep.KeepDays != keep || r.Unread != why || !r.SetAt.Equal(set) || r.Sweep.NoteKeepDays != 0 {
			t.Errorf("%s: acme's row is %+v, want %d days, unread %q, set at %s", what, r, keep, why, set)
		}
		if r := rows["machine"]; r.Backup.To != "/b" {
			t.Errorf("%s: the machine's row is %+v, want the backup's folder in it", what, r)
		}
		var names []string
		for _, h := range (checked{f: f}).Held() {
			names = append(names, h.Name)
		}
		if !slices.Equal(names, []string{"machine", "fleet-acme"}) {
			t.Errorf("%s: %v are swept, want the machine's and acme's", what, names)
		}
		if said := o.said(); len(said) != 1 {
			t.Errorf("%s: said %q, want tidy's one line", what, said)
		}
	}
	first := at
	round("the first round", 30, "", first)
	at = at.Add(time.Minute)
	round("nothing changed", 30, "", first)
	days = 60
	round("the files changed", 60, "", at)
	old := rowsOf(t, m)["fleet-acme"]
	old.Sweep.KeepDays = 5
	if err := m.PutUpkeepSettings(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	round("a restore's old row", 60, "", at)
	days, unread["acme"] = 1, errors.New("acme's line 9")
	at = at.Add(time.Minute)
	round("the files unread", 60, "acme's line 9", at)
	days = 60
	delete(unread, "acme")
	at = at.Add(time.Minute)
	round("read again", 60, "", at)
}

// Until a round has left the machine's row right no database is swept: not
// while its rows can't be read, nor after a restore put another database in
// its place.
//
// What it costs when this fails: the rows a backup brought back, with days
// from when it was made, delete what the files keep now.
func TestNothingIsSweptUnderRowsNoRoundChecked(t *testing.T) {
	t.Parallel()
	m := &machineDB{o: &opened{}, name: "machine"}
	f := NewFleets(time.Now)
	f.machine, f.dbs["acme"] = m, &fleetDB{}
	s := newSettler(f, Config{Sweep: func(string) (spec.SweepRule, error) { return ruleOf(30), nil }}, time.Now)
	held := func(what string, want int) {
		t.Helper()
		for _, c := range []checked{{f: f}, {f: f, anyFleet: true}} {
			if got := c.Held(); len(got) != want {
				t.Errorf("%s: %d databases held (any fleet %t), want %d", what, len(got), c.anyFleet, want)
			}
		}
	}
	held("before a round", 0)
	m.Down = errors.New("gone")
	if s.round(t.Context()) {
		t.Error("a round whose rows can't be read says the machine's is right")
	}
	held("the rows unread", 0)
	m.Down = nil
	s.round(t.Context())
	held("after a round", 2)
	f.openMachine = func() (MachineDatabase, error) { return &machineDB{}, nil }
	f.upkeep = restoring{}
	if _, err := f.restoreMachine(t.Context(), "/b/machine"); err != nil {
		t.Fatal(err)
	}
	held("after a restore", 0)
	s.round(t.Context())
	held("the round after it", 2)
}

// watched is an Upkeep that hands on the days the machine's row says as its
// sweep and its backup begin.
type watched struct {
	Upkeep
	began chan int
}

func (w watched) begins(ctx context.Context, held spec.HeldDatabases) {
	days := -1
	for _, h := range held.Held() {
		if m, ok := h.DB.(spec.UpkeepSettingsRows); ok {
			if all, err := m.UpkeepSettings(ctx); err == nil && len(all) == 1 {
				days = all[0].Sweep.KeepDays
			}
		}
	}
	w.began <- days
}

func (w watched) Sweep(ctx context.Context, held spec.HeldDatabases)     { w.begins(ctx, held) }
func (w watched) Scheduled(ctx context.Context, held spec.HeldDatabases) { w.begins(ctx, held) }
func (watched) Measure(context.Context, spec.HeldDatabases)              {}
func (watched) Tidying() bool                                            { return false }

// oldRows are databases whose machine's holds m, with the rows an engine
// before this one left.
type oldRows struct {
	*opened
	m *machineDB
}

func (o oldRows) Machine(context.Context) (MachineDatabase, error) { return o.m, nil }

// An engine that starts sweeps and backs up nothing until its first round of
// the settings has ended, and then under what the files say now.
//
// What it costs when this fails: keep_days raised while the Engine was down
// is read a round late, and the start's sweep deletes by the old one.
func TestTheSweepWaitsForTheFirstRoundOfTheSettings(t *testing.T) {
	t.Parallel()
	o := &opened{}
	m := &machineDB{o: o, name: "machine"}
	if err := m.PutUpkeepSettings(t.Context(), spec.UpkeepSettings{Database: "machine", SetAt: time.Now(),
		Sweep: spec.SweepRule{KeepDays: 1, From: "the default", Every: time.Hour}}); err != nil {
		t.Fatal(err)
	}
	w, reading := watched{began: make(chan int, 2)}, make(chan struct{})
	done, _, stop := running(t, Config{Folder: filepath.Join(testkit.ShortDir(t), door.Folder), Databases: oldRows{o, m}, Upkeep: w, Tick: time.Hour,
		Sweep: func(string) (spec.SweepRule, error) { <-reading; return ruleOf(90), nil }})
	left := 2 // the sweep and the backup
	select {
	case days := <-w.began:
		left--
		t.Errorf("upkeep began before the settings were read, under a row of %d days", days)
	case <-time.After(200 * time.Millisecond):
	}
	close(reading)
	for range left {
		select {
		case days := <-w.began:
			if days != 90 {
				t.Errorf("upkeep began under %d days, want the files' 90", days)
			}
		case <-time.After(time.Minute):
			t.Fatal("upkeep did not begin within a minute of the settings' first round")
		}
	}
	stop()
	if err := <-done; err != nil && !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("the engine's end: %v", err)
	}
}
