package process

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// chains is opened, whose fleets keep the ledger lines appended to them.
type chains struct {
	*opened
	mu    sync.Mutex
	lines map[string][]ledger.Line
	kept  *machineDB // the machine's database, the same one each start, which holds the runs
}

func (c *chains) Machine(context.Context) (MachineDatabase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil {
		c.kept = &machineDB{o: c.opened, name: "machine"}
	}
	return c.kept, nil
}

type chainDB struct {
	fleetDB
	all  *chains
	name string
}

func (c *chains) Fleet(_ context.Context, name string) (FleetDatabase, error) {
	return chainDB{closer: closer{o: c.opened, name: name}, all: c, name: name}, nil
}

func (d chainDB) Head(context.Context, string) (spec.Head, error) {
	d.all.mu.Lock()
	defer d.all.mu.Unlock()
	if l := d.all.lines[d.name]; len(l) > 0 {
		return spec.Head{Seq: uint64(len(l)), Hash: l[len(l)-1].Hash}, nil
	}
	return spec.Head{}, nil
}

func (d chainDB) Append(_ context.Context, b []byte) (spec.Head, error) {
	var l ledger.Line
	if err := json.Unmarshal(b, &l); err != nil {
		return spec.Head{}, err
	}
	d.all.mu.Lock()
	defer d.all.mu.Unlock()
	d.all.lines[d.name] = append(d.all.lines[d.name], l)
	return spec.Head{}, nil
}

// An engine started again says in each owned fleet's ledger how long it was
// down, before it listens, and a first start says nothing.
//
// What it costs when this fails: a command run while the engine was down
// leaves no line, and the record reads as if nothing happened.
func TestAStartSaysHowLongTheEngineWasDown(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	list := &heldList{}
	for _, name := range []string{"acme", "tidy"} {
		if _, err := list.Hand(t.Context(), spec.Fleet{Name: name, File: roster(t, name+".toml")}); err != nil {
			t.Fatal(err)
		}
	}
	dbs := &chains{opened: &opened{}, lines: map[string][]ledger.Line{}}
	at := func(hour int) time.Time { return time.Date(2026, 12, 7, hour, 0, 0, 0, time.UTC) }
	run := func(hour int) {
		done, _, stop := running(t, Config{Folder: filepath.Join(home, door.Folder), Databases: dbs, List: list, Machine: "box", Down: ledger.DownLine,
			Now: func() time.Time { return at(hour) }})
		stop()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	run(1)
	if len(dbs.lines) != 0 {
		t.Fatalf("a first start wrote %+v", dbs.lines)
	}
	run(3)
	ran := at(2) // a command run while it was down
	for _, name := range []string{"acme", "tidy"} {
		got := dbs.lines[name]
		if len(got) != 1 || got[0].Action != ledger.Gap || got[0].By != "engine" || got[0].Machine != "box" || got[0].Project != name {
			t.Fatalf("%s's ledger: %+v", name, got)
		}
		from, to, ok := ledger.DownSpan(got[0].Reason)
		if !ok || !from.Equal(at(1)) || !to.Equal(at(3)) || ran.Before(from) || ran.After(to) {
			t.Errorf("%s's gap %q reads as %s to %s, %v", name, got[0].Reason, from, to, ok)
		}
	}
}
