package process

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Test: a fleet whose database went unused for the idle
// time has it closed, and stays owned; its next call opens it again. A fleet
// used within the idle time keeps its database.
//
// What it costs when this fails: every fleet the Engine ever opened holds its
// database's memory until the Engine stops, or a fleet in use loses its
// database under a call.
func TestAnIdleFleetsDatabaseClosesAndOpensAgainAtItsNextCall(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f, _ := wiredFleets(t, dbs, nil, nil)
	at := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	f.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	step := func(d time.Duration) { mu.Lock(); defer mu.Unlock(); at = at.Add(d) }
	file := roster(t, "skein.toml")
	for _, name := range []string{"acme", "tidy"} {
		if _, err := f.Own(spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatal(err)
		}
	}
	step(9 * time.Minute)
	if _, err := f.Rows(context.Background(), "tidy"); err != nil {
		t.Fatal(err)
	}
	step(time.Minute)
	var said []string
	say := func(format string, _ ...any) { said = append(said, format) }
	if got := f.CloseIdle(f.now(), 10*time.Minute, say); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("closed %q after acme went 10 minutes unused and tidy 1, want acme alone", got)
	}
	if len(said) != 1 {
		t.Errorf("said %q, want one line for acme's close", said)
	}
	if owned := f.Owned(); len(owned) != 2 {
		t.Errorf("owned %+v after an idle close, want both fleets", owned)
	}
	if _, err := f.Rows(context.Background(), "acme"); err != nil {
		t.Fatalf("acme's rows after its idle close: %v", err)
	}
	if got, want := dbs.said(), []string{"open acme", "open tidy", "closing acme", "close acme", "open acme"}; !slices.Equal(got, want) {
		t.Errorf("the databases %q, want %q", got, want)
	}
}

// Test: no idle close runs while a backup or an export
// reads a database whole.
//
// What it costs when this fails: a backup copies a database that closes
// under it, and the backup is torn.
func TestNoIdleCloseWhileABackupReadsADatabase(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f, _ := wiredFleets(t, dbs, nil, nil)
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	f.copying.RLock()
	got := f.CloseIdle(later, time.Minute, func(string, ...any) {})
	f.copying.RUnlock()
	if len(got) != 0 || slices.Contains(dbs.said(), "close acme") {
		t.Errorf("closed %q while a backup read, the databases %q", got, dbs.said())
	}
	if got := f.CloseIdle(later, time.Minute, func(string, ...any) {}); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("closed %q once the backup ended, want acme", got)
	}
}

// Test: the Engine's own worker handing out a fleet's database is no use of
// it: a fleet only the worker asks for closes at the idle time, and one a
// hook, a command or a page asked for within it keeps its database.
//
// What it costs when this fails: a quiet fleet's database, tens of megabytes
// each, stays open for as long as its worker runs, which is as long as the
// fleet is owned.
func TestTheWorkersRoundsAreNoUseOfAFleetsDatabase(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f, _ := wiredFleets(t, dbs, nil, nil)
	at := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	f.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	step := func(d time.Duration) { mu.Lock(); defer mu.Unlock(); at = at.Add(d) }
	file := roster(t, "skein.toml")
	for _, name := range []string{"acme", "tidy"} {
		if _, err := f.Own(spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatal(err)
		}
	}
	worker := door.WithAsker(context.Background(), door.WorkerAsker)
	asker := door.WithAsker(context.Background(), "skein status")
	for range 11 {
		step(time.Minute)
		if _, err := f.Rows(worker, "acme"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Ledger(worker, "tidy", false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.Rows(context.Background(), "tidy"); err != nil { // an unnamed asker, an old binary's
		t.Fatal(err)
	}
	if got := f.CloseIdle(f.now(), 10*time.Minute, func(string, ...any) {}); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("closed %q after acme's worker alone asked for 11 minutes, want acme alone", got)
	}
	if _, err := f.Rows(asker, "acme"); err != nil { // opened again by a command
		t.Fatal(err)
	}
	step(8 * time.Minute)
	if _, err := f.Rows(worker, "acme"); err != nil {
		t.Fatal(err)
	}
	step(time.Minute)
	if got := f.CloseIdle(f.now(), 10*time.Minute, func(string, ...any) {}); slices.Contains(got, "acme") {
		t.Errorf("closed %q, but a command asked for acme within the window", got)
	}
}
