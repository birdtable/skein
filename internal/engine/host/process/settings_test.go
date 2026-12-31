package process

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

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
		if right := s.round(t.Context()); !slices.Equal(right, []string{"machine", "fleet-acme"}) {
			t.Errorf("%s: the rows of %v are right, want the machine's and acme's", what, right)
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

// settles is an Upkeep that hands on the databases it is told are right.
type settles struct {
	Upkeep
	told chan []string
}

func (s settles) Settled(_ context.Context, databases []string) error {
	s.told <- databases
	return nil
}

// skein-database is told which databases' rows are right only once a round
// has made them so, none while the rows can't be read, and again at once when
// another copy of the machine's may be in place, with no Tick waited for.
//
// What it costs when this fails: the rows a backup brought back, with days
// from when it was made, delete what the files keep now.
func TestSkeinDatabaseIsToldOfTheRowsARoundLeftRight(t *testing.T) {
	t.Parallel()
	m := &machineDB{o: &opened{}, name: "machine"}
	f := NewFleets(time.Now)
	f.machine, f.dbs["acme"] = m, &fleetDB{}
	up, reading := settles{told: make(chan []string)}, make(chan struct{})
	f.upkeep = up
	m.Down = errors.New("gone")
	ctx, end := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		f.settling(ctx, Config{Tick: time.Hour, Sweep: func(string) (spec.SweepRule, error) { <-reading; return ruleOf(90), nil }}, time.Now)
	}()
	told := func(what string, want ...string) {
		t.Helper()
		select {
		case got := <-up.told:
			if !slices.Equal(got, want) {
				t.Errorf("%s: %v are said right, want %v", what, got, want)
			}
		case <-time.After(time.Minute):
			t.Fatalf("%s: nothing was said within a minute", what)
		}
	}
	select {
	case got := <-up.told:
		t.Errorf("%v were said right before the files were read", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(reading)
	told("the rows unread")
	m.Down = nil // the round is over: it waits for the next
	f.settleAgain()
	told("asked again", "machine", "fleet-acme")
	if rows := rowsOf(t, m); rows["fleet-acme"].Sweep.KeepDays != 90 {
		t.Errorf("acme's row is %+v, want the files' 90 days", rows["fleet-acme"])
	}
	end()
	<-ended
}
