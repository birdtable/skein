package process

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// opened is a Databases that opens nothing real: it keeps, in order, each
// open and close it was asked for, and refuses the names in refuse.
type opened struct {
	mu     sync.Mutex
	log    []string
	refuse map[string]error
	// closeErr is the error a fleet's Close gives.
	closeErr error
}

func (o *opened) say(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.log = append(o.log, s)
}

func (o *opened) said() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.log)
}

// closer is a database's Close that says so.
type closer struct {
	o    *opened
	name string
	err  error
}

func (c closer) Close() error { c.o.say("close " + c.name); return c.err }

// fleetDB is a fleet's database that only closes: no test here writes
// through it.
type fleetDB struct {
	spec.Store
	door.Rows
	closer
}

// machineDB is the machine's database: the contract's count, and a Close
// that says so.
type machineDB struct {
	contract.Kept
	closer
}

func (o *opened) Machine(context.Context) (MachineDatabase, error) {
	if err := o.refuse["machine"]; err != nil {
		return nil, err
	}
	o.say("open machine")
	return &machineDB{o: o, name: "machine"}, nil
}

// Has is whether name was ever opened here.
func (o *opened) Has(name string) (bool, error) {
	return slices.Contains(o.said(), "open "+name), nil
}

func (o *opened) Fleet(_ context.Context, name string) (FleetDatabase, error) {
	if err := o.refuse[name]; err != nil {
		return nil, err
	}
	o.say("open " + name)
	return fleetDB{o: o, name: name, err: o.closeErr}, nil
}

// The engine opens the machine's database before it listens, and counts a
// send and keeps a holding of its room there; it opens a fleet's as
// it owns the fleet, closes a fleet's as it lets it go, and at the stop
// closes every fleet's database still open, then the machine's.
//
// What it costs when this fails: the engine says it is up with no database
// behind it, or a stop leaves a database open for the next start to trip
// on.
func TestTheEngineOpensItsDatabasesAndClosesThemAtTheStop(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dbs := &opened{}
	heard := make(chan string, 1)
	done := make(chan error, 1)
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	go func() {
		done <- Run(ctx, Config{Folder: folder, Databases: dbs, Listening: func(addr string) {
			dbs.say("listening")
			heard <- addr
		}})
	}()
	var addr string
	select {
	case addr = <-heard:
	case err := <-done:
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
		}
		t.Fatalf("Run returned before it listened: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not listen within 10 s")
	}
	file, c := roster(t, "skein.toml"), spec.DoorVersion
	for _, name := range []string{"acme", "tidy"} {
		var owned spec.EngineFleets
		if code := ask(t, addr, door.OwnPath, fmt.Sprintf(`{"contract":%d,"name":%q,"file":%q}`, c, name, file), &owned); code != http.StatusOK {
			t.Fatalf("own %s: %d %+v", name, code, owned)
		}
	}
	var left spec.EngineFleets
	if code := ask(t, addr, door.LetGoPath, fmt.Sprintf(`{"contract":%d,"name":"tidy"}`, c), &left); code != http.StatusOK {
		t.Fatalf("let tidy go: %d %+v", code, left)
	}
	// a send is counted in the machine's database, with no fleet named
	for want := range 2 {
		var counted spec.EngineSentCount
		body := fmt.Sprintf(`{"contract":%d,"project":"tidy","agent":"hub","to":"builder","at":"2026-01-02T15:04:05Z","window":60000000000,"limit":6}`, c)
		if code := ask(t, addr, spec.EngineSentPath, body, &counted); code != http.StatusOK || counted.Before != want {
			t.Errorf("send %d: %d %+v, want %d before it", want+1, code, counted, want)
		}
	}
	// and a holding of its room, kept there too
	hold := fmt.Sprintf(`{"contract":%d,"machine":"box","resource":"login","holder":"hub","amount":1,"since":"2026-01-02T15:04:05Z"}`, c)
	var room spec.EngineRoom
	if code := ask(t, addr, spec.EngineHoldRoomPath, hold, &spec.EngineDone{}); code != http.StatusOK {
		t.Errorf("hold a login: %d", code)
	}
	if code := ask(t, addr, spec.EngineRoomHeldPath, fmt.Sprintf(`{"contract":%d,"machine":"box"}`, c), &room); code != http.StatusOK || len(room.Holdings) != 1 {
		t.Errorf("box's room: %d %+v, want the login", code, room)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the stop: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop within 10 s of its context ending")
	}
	want := []string{"open machine", "listening", "open acme", "open tidy", "close acme", "close machine", "close tidy"}
	got := dbs.said()
	slices.Sort(got[max(len(got)-3, 0):]) // the stop closes side by side
	if !slices.Equal(got, want) {
		t.Errorf("the databases were\n%q\nwant\n%q", got, want)
	}
}

// A machine database that won't open is the engine's refusal to start: it
// says why, and nothing listens.
//
// What it costs when this fails: the engine answers "up" with no database,
// and every write it takes is lost.
func TestAMachineDatabaseThatWontOpenStartsNothing(t *testing.T) {
	t.Parallel()
	dbs := &opened{refuse: map[string]error{"machine": errors.New("disk full")}}
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	told := false
	err := Run(t.Context(), Config{Folder: folder, Databases: dbs, Listening: func(string) { told = true }})
	if err == nil || !strings.Contains(err.Error(), "the machine's database can't be opened") || !strings.Contains(err.Error(), "disk full") || told {
		t.Errorf("Run: %v, told it listens: %v", err, told)
	}
	if _, serr := os.Lstat(filepath.Join(folder, door.Name)); serr == nil {
		t.Error("a socket was made though the engine did not start")
	}
}

// A fleet whose database won't open is not owned, and the refusal says
// why; a fleet's database that fails to close is said as the fleet is let
// go all the same.
//
// What it costs when this fails: the engine owns a fleet whose rows it
// can't keep, or a fleet stays owned because its file did not close.
func TestAFleetIsOwnedWithItsDatabaseOpen(t *testing.T) {
	t.Parallel()
	dbs := &opened{refuse: map[string]error{"tidy": errors.New("locked by another process")}, closeErr: errors.New("busy")}
	f := NewFleets(time.Now)
	f.open = func(name string) (FleetDatabase, error) { return dbs.Fleet(t.Context(), name) }
	file := roster(t, "skein.toml")
	if _, err := f.Own(spec.Fleet{Name: "tidy", File: file}); err == nil || !strings.Contains(err.Error(), "tidy's database can't be opened") || !strings.Contains(err.Error(), "locked by another process") {
		t.Errorf("own tidy: %v", err)
	}
	if owned, err := f.Own(spec.Fleet{Name: "acme", File: file}); err != nil || len(owned) != 1 || owned[0].Name != "acme" {
		t.Fatalf("own acme: %+v %v", owned, err)
	}
	if _, err := f.Own(spec.Fleet{Name: "acme", File: file}); err != nil {
		t.Errorf("own acme again: %v", err)
	}
	if _, err := f.LetGo("acme"); err == nil || !strings.Contains(err.Error(), "acme is let go, and its database did not close") {
		t.Errorf("let acme go: %v", err)
	}
	if got, want := dbs.said(), []string{"open acme", "close acme"}; len(f.Owned()) != 0 || !slices.Equal(got, want) {
		t.Errorf("owned %+v, the databases %q; want none owned and %q", f.Owned(), got, want)
	}
}

// An owned fleet's rows are its open database, which the door writes
// through; a name skein.toml does not allow, a fleet not owned, or let go,
// and a fleet owned with no database open are refused, the first two as
// the door's 400 and 404.
//
// What it costs when this fails: the door writes a fleet's rows into
// another fleet's database, or into one the engine closed.
func TestAnOwnedFleetsRowsAreItsOpenDatabase(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f := NewFleets(time.Now)
	f.open = func(name string) (FleetDatabase, error) { return dbs.Fleet(t.Context(), name) }
	file := roster(t, "skein.toml")
	if _, err := f.Rows(context.Background(), "../acme"); !errors.Is(err, door.ErrInvalid) {
		t.Errorf("rows of a name skein.toml does not allow: %v", err)
	}
	if _, err := f.Rows(context.Background(), "acme"); !errors.Is(err, door.ErrNotOwned) {
		t.Errorf("rows of a fleet not owned: %v", err)
	}
	for _, name := range []string{"acme", "tidy"} {
		if _, err := f.Own(spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatalf("own %s: %v", name, err)
		}
	}
	if rows, err := f.Rows(context.Background(), "acme"); err != nil || rows.(fleetDB).name != "acme" {
		t.Errorf("acme's rows: %+v, %v", rows, err)
	}
	if _, err := f.LetGo("acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Rows(context.Background(), "acme"); !errors.Is(err, door.ErrNotOwned) {
		t.Errorf("rows of a fleet let go: %v", err)
	}
	bare := NewFleets(time.Now)
	if _, err := bare.Own(spec.Fleet{Name: "acme", File: file}); err != nil {
		t.Fatal(err)
	}
	if _, err := bare.Rows(context.Background(), "acme"); err == nil || !strings.Contains(err.Error(), "no database open") {
		t.Errorf("rows of a fleet owned with no database: %v", err)
	}
}

func (*machineDB) PutMachineEvents(context.Context, []spec.SpoolEvent) error { return nil }

// A fleet the engine does not own has its ledger all the same: a write opens
// its database by name, once, and puts the fleet on no list and no worker;
// a read of a fleet with no database opens and makes none. Owning it later
// takes the database already open.
//
// What it costs when this fails: a command's line is refused for a fleet no
// watch runs, a read leaves a database behind, or two writers open one file.
func TestALedgerNeedsNoOwnedFleet(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	f := NewFleets(time.Now)
	f.open = func(name string) (FleetDatabase, error) { return dbs.Fleet(t.Context(), name) }
	f.has = dbs.Has
	if rows, err := f.Ledger(context.Background(), "tidy", false); rows != nil || err != nil {
		t.Errorf("a read of a fleet with no database: %+v, %v; want none and no error", rows, err)
	}
	if _, err := f.Ledger(context.Background(), "../tidy", true); !errors.Is(err, door.ErrInvalid) {
		t.Errorf("a name skein.toml does not allow: %v", err)
	}
	for _, write := range []bool{true, false, true} {
		if rows, err := f.Ledger(context.Background(), "acme", write); err != nil || rows.(fleetDB).name != "acme" {
			t.Fatalf("acme's ledger: %+v, %v", rows, err)
		}
	}
	if workers, err := f.Workers(); err != nil || len(workers) != 0 || len(f.Owned()) != 0 {
		t.Errorf("owned %+v, workers %+v, %v; want neither", f.Owned(), workers, err)
	}
	if _, err := f.Rows(context.Background(), "acme"); !errors.Is(err, door.ErrNotOwned) {
		t.Errorf("rows of a fleet only its ledger opened: %v", err)
	}
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	if err := f.closeAll(); err != nil {
		t.Fatal(err)
	}
	if got, want := dbs.said(), []string{"open acme", "close acme"}; !slices.Equal(got, want) {
		t.Errorf("the databases %q, want %q", got, want)
	}
}
