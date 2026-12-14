//go:build cgo

package perf

import (
	"bytes"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// smallFleetDB is a fleet database a test writes in seconds: the shape of
// the scale one, far fewer rows.
func smallFleetDB(seed uint64) FleetDB {
	return FleetDB{Agents: 4, Days: 3, Events: 12, Ledger: 3, PayloadEvery: 4, PayloadBytes: 2 << 10, Seed: seed}
}

// fileSum is DBDigest of the file at path.
func fileSum(t *testing.T, path string) string {
	t.Helper()
	s, err := DBDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// One seed writes the same fleet database twice, through the store's own
// writer: the same bytes past DuckDB's main header, which holds an
// identifier DuckDB draws for each new file. Another seed writes another. What it wrote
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
	if a, b := fileSum(t, p1), fileSum(t, p2); a != b {
		t.Errorf("one seed wrote two databases: %s and %s", a, b)
	}
	want := DBCounts{Events: 4 * 3 * 12, Payloads: 4 * 3 * 12 / 4, Ledger: 4 * 3 * 3}
	if c1.Events != want.Events || c1.Payloads != want.Payloads || c1.Ledger != want.Ledger {
		t.Errorf("counted %+v, want %d events, %d payloads, %d ledger lines", c1, want.Events, want.Payloads, want.Ledger)
	}
	if c1.Bytes <= 0 || c1.Bytes != c2.Bytes || c1.Took <= 0 {
		t.Errorf("the size and the build time: %+v and %+v", c1, c2)
	}
	if p3, _ := write(smallFleetDB(8)); fileSum(t, p3) == fileSum(t, p1) {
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
