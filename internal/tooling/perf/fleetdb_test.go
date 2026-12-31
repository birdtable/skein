//go:build cgo

package perf

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// smallFleetDB is a fleet database a test writes in seconds: the shape of
// the scale one, far fewer rows.
func smallFleetDB(seed uint64) FleetDB {
	return FleetDB{Agents: 4, Days: 3, Events: 12, Ledger: 3, PayloadEvery: 4, PayloadBytes: 2 << 10, Seed: seed}
}

// rowsSum is what an export pins of the database at path: every row of every
// table in order, but for the name the copy has for itself.
func rowsSum(t *testing.T, path string) string {
	t.Helper()
	w, err := store.OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	dir, _, err := w.Export(t.Context(), "rows")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "sum.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// One seed writes the same fleet database twice, through the store's own
// writer: the same rows in the same order, and as many bytes. The files differ
// in what is drawn for each new one, DuckDB's identifier and the copy's name.
// Another seed writes another. What it wrote
// is what it counted: the database holds its events, and its ledger reads
// back as one whole chain, line for line.
//
// What it costs when this fails: the budget run measures a round on a
// different fleet each time, so a regression it finds cannot be built
// again, and a database the store's writer did not write could pass a
// shape the Engine never reads.
func TestOneSeedWritesTheSameFleetDatabaseTwice(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := smallFleetDB(7)
	write := func(s FleetDB) (string, DBCounts) {
		t.Helper()
		dir := isolate.TempDir(t)
		c, err := WriteFleetDB(ctx, dir, s)
		if err != nil {
			t.Fatal(err)
		}
		return c.Path, c
	}
	p1, c1 := write(s)
	p2, c2 := write(s)
	first := rowsSum(t, p1)
	if b := rowsSum(t, p2); first != b {
		t.Errorf("one seed wrote two databases: %s and %s", first, b)
	}
	want := DBCounts{Events: 4 * 3 * 12, Payloads: 4 * 3 * 12 / 4, Ledger: 4 * 3 * 3}
	if c1.Events != want.Events || c1.Payloads != want.Payloads || c1.Ledger != want.Ledger {
		t.Errorf("counted %+v, want %d events, %d payloads, %d ledger lines", c1, want.Events, want.Payloads, want.Ledger)
	}
	if c1.Bytes <= 0 || c1.Bytes != c2.Bytes || c1.Took <= 0 {
		t.Errorf("the size and the build time: %+v and %+v", c1, c2)
	}
	if p3, _ := write(smallFleetDB(8)); rowsSum(t, p3) == first {
		t.Error("two seeds wrote one database")
	}

	st, err := store.OpenWriter(ctx, p1)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var lines bytes.Buffer
	if err := st.LedgerLines(ctx, Machine, &lines); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(lines.String(), "\n"); n != want.Ledger {
		t.Errorf("the ledger reads back %d lines, want %d", n, want.Ledger)
	}
	held, err := st.EventsOfKind(ctx, Project, "", Epoch(), Epoch().AddDate(0, 0, s.Days))
	if err != nil || len(held) != want.Events {
		t.Errorf("the database holds %d events (%v), want %d", len(held), err, want.Events)
	}
}

// The scale fleet is the epic's: 40 agents, three weeks, and enough
// payload that the database passes 200 MB on disk, which PayloadTotal
// estimates from the counts before anything is written.
//
// What it costs when this fails: the budget run measures a fleet smaller
// than the live ones, and a cost that grows with history stays under its
// limit.
func TestTheScaleFleetIsFortyAgentsOverThreeWeeksPast200MB(t *testing.T) {
	t.Parallel()
	s := ScaleFleetDB(1)
	if s.Agents != 40 || s.Days != 21 {
		t.Errorf("the scale fleet: %+v", s)
	}
	if b := s.PayloadTotal(); b < 200<<20 {
		t.Errorf("the scale fleet's payloads come to %d MB, under 200", b>>20)
	}
}

// A cache keeps one database a key: the first ask writes it and moves it
// into place whole, the second reads the one kept and writes nothing, and
// another seed is another key.
func TestTheCacheKeepsOneFleetDatabaseAKey(t *testing.T) {
	t.Parallel()
	cache, s := isolate.TempDir(t), smallFleetDB(3)
	p1, wrote, err := CachedFleetDB(t.Context(), cache, s)
	if err != nil || wrote == nil || wrote.Events != 144 {
		t.Fatalf("the first ask: %s, %+v, %v", p1, wrote, err)
	}
	p2, wrote, err := CachedFleetDB(t.Context(), cache, s)
	if err != nil || wrote != nil || p2 != p1 {
		t.Errorf("the second ask: %s (first %s), wrote %+v, %v", p2, p1, wrote, err)
	}
	if other := smallFleetDB(4); other.Key() == s.Key() {
		t.Errorf("seeds 3 and 4 share the key %s", s.Key())
	}
	left, _ := os.ReadDir(cache)
	if len(left) != 1 || left[0].Name() != s.Key() {
		t.Errorf("the cache holds %v, want only %s", left, s.Key())
	}
}

// The ledger appended after names the machine asked, as a chain of its
// own from the first line beside the one WriteFleetDB wrote: a round reads
// its own machine's chain, and a host's name is known only in the run.
func TestTheLedgerAppendedNamesTheMachineAsked(t *testing.T) {
	t.Parallel()
	s := smallFleetDB(5)
	c, err := WriteFleetDB(t.Context(), isolate.TempDir(t), s)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := AppendFleetLedger(t.Context(), c.Path, s, "spare"); err != nil || n != 36 {
		t.Fatalf("appended %d lines, %v; want 36", n, err)
	}
	w, err := store.OpenWriter(t.Context(), c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for machine, want := range map[string]int{"spare": 36, Machine: 36} {
		var buf bytes.Buffer
		if err := w.LedgerLines(t.Context(), machine, &buf); err != nil || strings.Count(buf.String(), "\n") != want {
			t.Errorf("%s's chain: %d lines, %v; want %d", machine, strings.Count(buf.String(), "\n"), err, want)
		}
	}
}
