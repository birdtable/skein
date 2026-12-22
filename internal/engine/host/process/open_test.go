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

// wiredDB is a fleet's database whose writer can be told to announce its
// commits and its long holds, and whose Close says it began, and sends on
// began where began is set, then waits for hold to close, where hold is set.
type wiredDB struct {
	fleetDB
	mu        sync.Mutex
	announced bool
	slowTold  bool
	hold      chan struct{}
	began     chan struct{}
}

func (w *wiredDB) Announce(tell func([]spec.Moved)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.announced = tell != nil
}

func (w *wiredDB) TellSlow(tell func(string, time.Duration)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.slowTold = tell != nil
}

func (w *wiredDB) wired() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.announced && w.slowTold
}

func (w *wiredDB) Close() error {
	w.o.say("closing " + w.name)
	if w.began != nil {
		w.began <- struct{}{}
	}
	if w.hold != nil {
		<-w.hold
	}
	return w.closer.Close()
}

// wiredFleets is a keeper whose fleets' databases are wiredDBs, each one
// opened kept in order; hold and began are each one's.
func wiredFleets(t *testing.T, dbs *opened, hold, began chan struct{}) (*Fleets, func() []*wiredDB) {
	t.Helper()
	var mu sync.Mutex
	var made []*wiredDB
	f := NewFleets(time.Now)
	f.say = func(string, ...any) {}
	f.open = func(name string) (FleetDatabase, error) {
		db, err := dbs.Fleet(t.Context(), name)
		if err != nil {
			return nil, err
		}
		w := &wiredDB{fleetDB: db.(fleetDB), hold: hold, began: began}
		mu.Lock()
		defer mu.Unlock()
		made = append(made, w)
		return w, nil
	}
	f.has = dbs.Has
	return f, func() []*wiredDB { mu.Lock(); defer mu.Unlock(); return slices.Clone(made) }
}

// Test: an owned fleet whose database was closed is
// opened again at its next call, wired as an owned fleet's is, so its
// commits reach the stream again; a restore's reopen is wired the same way.
//
// What it costs when this fails: a fleet the engine closed for idleness
// refuses every row until the engine restarts, or its commits stop reaching
// the page.
func TestAClosedFleetsDatabaseOpensAgainWiredAtItsNextCall(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f, made := wiredFleets(t, dbs, nil, nil)
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	err := f.shut("acme")
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if made()[0].wired() {
		t.Error("the closed database is still wired")
	}
	rows, err := f.Rows(context.Background(), "acme")
	if err != nil {
		t.Fatalf("rows of acme after its close: %v", err)
	}
	if got := made(); len(got) != 2 || rows != FleetDatabase(got[1]) || !got[1].wired() {
		t.Errorf("acme's rows after its close are not a second database, wired: %d opened", len(got))
	}
	if got, want := dbs.said(), []string{"open acme", "closing acme", "close acme", "open acme"}; !slices.Equal(got, want) {
		t.Errorf("the databases %q, want %q", got, want)
	}
}

// Test: a let-go closes its fleet's database outside
// the engine's lock, so another fleet's call goes on while the close runs,
// and the same fleet's reopen waits until the close has ended, since DuckDB
// keeps a database by its path until then.
//
// What it costs when this fails: every fleet's hook waits out one fleet's
// close, up to the 30 s a close waits for reads, or a reopen gets the
// database still closing.
func TestALetGosCloseHoldsNoOtherFleetAndItsReopenWaitsForIt(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	hold, began, asked := make(chan struct{}), make(chan struct{}, 1), make(chan struct{}, 1)
	f, _ := wiredFleets(t, dbs, hold, began)
	// The reopen below reads whether acme has a database under the engine's
	// lock, then waits for acme's close with the lock let go; acme's close
	// takes the lock again before it ends, so it ends after the reopen waits.
	f.has = func(name string) (bool, error) { asked <- struct{}{}; return dbs.Has(name) }
	file := roster(t, "skein.toml")
	for _, name := range []string{"acme", "tidy"} {
		if _, err := f.Own(spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatal(err)
		}
	}
	let := make(chan error, 1)
	go func() { _, err := f.LetGo("acme"); let <- err }()
	<-began
	other := make(chan error, 1)
	go func() { _, err := f.Rows(context.Background(), "tidy"); other <- err }()
	select {
	case err := <-other:
		if err != nil {
			t.Fatalf("tidy's rows while acme's database closes: %v", err)
		}
	case <-time.After(5 * time.Second):
		close(hold)
		t.Fatal("tidy's rows waited 5 s on acme's close")
	}
	reopened := make(chan error, 1)
	go func() { _, err := f.Ledger(context.Background(), "acme", false); reopened <- err }()
	<-asked
	early := false
	select {
	case <-reopened:
		early = true
		t.Error("acme's database opened again while its close still ran")
	case <-time.After(200 * time.Millisecond):
	}
	close(hold)
	if err := <-let; err != nil {
		t.Fatal(err)
	}
	if !early {
		if err := <-reopened; err != nil {
			t.Fatal(err)
		}
	}
	if got, want := dbs.said(), []string{"open acme", "open tidy", "closing acme", "close acme", "open acme"}; !slices.Equal(got, want) {
		t.Errorf("the databases %q, want %q", got, want)
	}
}

// Test: a fleet's last use is when its database was
// opened or last handed to a caller, by Rows or Ledger; the engine's own
// loops, which read databases(), are no use of it.
//
// What it costs when this fails: the clock's tick every 2 s keeps every
// fleet in use, so none is ever idle, or a fleet in use reads as idle.
func TestAFleetsLastUseIsItsLastHandOutAndNotTheLoops(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f, _ := wiredFleets(t, dbs, nil, nil)
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	f.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	step := func(d time.Duration) { mu.Lock(); defer mu.Unlock(); at = at.Add(d) }
	used := func() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.used["acme"] }
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	if got := used(); !got.Equal(at) {
		t.Errorf("acme last used %v after its database opened, want %v", got, at)
	}
	step(time.Minute)
	if _, err := f.Rows(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	want := at
	step(time.Minute)
	f.databases()
	if got := used(); !got.Equal(want) {
		t.Errorf("acme last used %v after the loops read it, want %v", got, want)
	}
	if _, err := f.Ledger(context.Background(), "acme", false); err != nil {
		t.Fatal(err)
	}
	if got := used(); !got.Equal(at) {
		t.Errorf("acme last used %v after its ledger was read, want %v", got, at)
	}
}

// Keeping says each fleet's last use and its asker, kept past the idle
// close, and the fleet's own worker is no use.
//
// What it costs when this fails: `skein engine` names the worker as who is
// keeping a fleet's database open, or forgets the use once it closed.
func TestKeepingSaysWhoLastUsedAFleetAndWhen(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f, _ := wiredFleets(t, dbs, nil, nil)
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return at }
	f.keeping = &spec.KeepingBook{}
	f.keeping.Put(spec.Keeping{Fleet: "acme", State: spec.KeepingKept})
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	if got := f.Keeping()[0]; got.LastUse != nil || got.UsedBy != "" {
		t.Errorf("a fleet nothing asked of reads used: %+v", got)
	}
	at = at.Add(time.Minute)
	if _, err := f.Rows(door.WithAsker(context.Background(), "skein hook"), "acme"); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	if _, err := f.Rows(door.WithAsker(context.Background(), door.WorkerAsker), "acme"); err != nil {
		t.Fatal(err)
	}
	got := f.Keeping()[0]
	if got.UsedBy != "skein hook" || got.LastUse == nil || !got.LastUse.Equal(at.Add(-time.Minute)) {
		t.Errorf("last use %+v, want skein hook a minute ago", got)
	}
	f.CloseIdle(at.Add(time.Hour), time.Minute, func(string, ...any) {})
	if got := f.Keeping()[0]; got.UsedBy != "skein hook" {
		t.Errorf("the use was forgotten with the close: %+v", got)
	}
}

// Test: a fleet let go while its database closes is off the list already,
// so a reading of the list made during the close does not own it again.
//
// What it costs when this fails: a stop that follows a let-go is refused,
// the fleet owned by an engine that was just told to let it go.
func TestAReadingDuringALetGosCloseDoesNotOwnTheFleetAgain(t *testing.T) {
	t.Parallel()
	hold, began := make(chan struct{}), make(chan struct{}, 1)
	f, _ := wiredFleets(t, &opened{}, hold, began)
	list := &heldList{}
	f.keep = func(fl spec.Fleet) error { _, err := list.Hand(t.Context(), fl); return err }
	f.drop = func(name string) error { _, err := list.Take(t.Context(), name); return err }
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	let := make(chan error, 1)
	go func() { _, err := f.LetGo("acme"); let <- err }()
	<-began
	read, followed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(followed)
		f.follow(func() ([]spec.Fleet, error) {
			defer close(read)
			return list.Read(t.Context())
		}, func(string, ...any) {})
	}()
	<-read
	close(hold)
	if err := <-let; err != nil {
		t.Fatal(err)
	}
	<-followed
	if o := f.Owned(); len(o) != 0 {
		t.Errorf("owned once let go: %v", o)
	}
}
