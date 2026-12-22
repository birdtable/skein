//go:build cgo

package main

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A line the Engine's own code appends to a fleet's ledger is kept in the
// fleet's database, with no socket between, a kind skein has no word for
// refused, and the fleet's events are read, never unread.
//
// What it costs when this fails: a SendMessage the Engine holds loses its
// ledger lines with their errors dropped, and a focused agent's messages are
// not held for it.
func TestTheEnginesOwnCodeReachesTheLedgerAndTheEvents(t *testing.T) { //nolint:paralleltest // it wires the program's ledger
	home := testkit.ShortDir(t)
	d, err := dirs.ReadHere(func(k string) string {
		return map[string]string{"HOME": home, "USERPROFILE": home, "XDG_STATE_HOME": filepath.Join(home, "s")}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	db, err := databases{dirs: d}.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rows := &ownRows{}
	rows.hand(func(context.Context, string, bool) (door.Rows, error) { return db, nil })
	wireSeams(rows, d.State, t.Logf)

	if err := ledger.Append(d, ledger.Line{Project: "acme", Agent: "builder-2", Action: ledger.Sent, By: "hub", Reason: "held"}); err != nil {
		t.Fatalf("the append: %v", err)
	}
	lines, bad, err := ledger.Read(d, "acme")
	if err != nil || bad != 0 || len(lines) != 1 || lines[0].Action != ledger.Sent || lines[0].Agent != "builder-2" {
		t.Errorf("acme's ledger: %+v, %d bad, %v", lines, bad, err)
	}
	if err := ledger.Append(d, ledger.Line{Project: "acme", Action: "no-such-kind"}); err == nil {
		t.Error("a line of a kind skein has no word for was kept")
	}
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		t.Fatalf("the events: %v", err)
	}
	if got, err := src.Between("acme", lines[0].At, lines[0].At); err != nil || len(got.Unread) != 0 {
		t.Errorf("acme's events: %+v, %v", got, err)
	}
}

// The start names each seam that is not wired.
//
// What it costs when this fails: an Engine with a seam left out starts, and
// loses what it should have recorded with nothing said until someone looks.
func TestAnUnwiredSeamIsNamedAtTheStart(t *testing.T) { //nolint:paralleltest // it unwires the program's seams
	kinds, state := ledger.KindOK, testkit.ShortDir(t)
	restore := spec.RegisterEvents(nil)
	t.Cleanup(func() { restore(); ledger.KindOK = kinds; wireSeams(&ownRows{}, state, t.Logf) })
	ledger.Use(nil)
	ledger.KindOK = nil

	err := unwired(state)
	if err == nil {
		t.Fatal("nothing was wired, and the start found no fault")
	}
	for _, seam := range []string{"the ledger", "the ledger's kinds", "events"} {
		if !strings.Contains(err.Error(), seam) {
			t.Errorf("%q is not named in %q", seam, err)
		}
	}
}

// A started Engine has handed its fleets' rows to its own ledger: a line
// appended in its process is read back.
//
// What it costs when this fails: every line the running Engine appends is
// refused as its rows not being open.
func TestAStartedEngineRecordsItsOwnLines(t *testing.T) { //nolint:paralleltest // run wires the program's ledger
	addr, getenv, stop := engineUp(t)
	defer stop()
	if code := ownAcme(t, addr, filepath.Join(getenv("HOME"), "skein.toml")); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.Append(d, ledger.Line{Project: "acme", Agent: "builder-2", Action: ledger.Sent, By: "hub", Reason: "held"}); err != nil {
		t.Fatalf("the append: %v", err)
	}
	if lines, _, err := ledger.Read(d, "acme"); err != nil || len(lines) == 0 || lines[len(lines)-1].Agent != "builder-2" {
		t.Errorf("acme's ledger: %+v, %v", lines, err)
	}
}
