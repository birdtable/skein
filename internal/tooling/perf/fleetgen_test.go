package perf

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

func made(t *testing.T, s Spec) (string, Counts) {
	t.Helper()
	dir := isolate.TempDir(t)
	c, err := Generate(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	return dir, c
}

func lines(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Count(b, []byte("\n"))
}

// One seed writes the same folder twice, byte for byte, and another seed
// writes another.
//
// What it costs when this fails: a bound counted over the fleet is counted
// over a different fleet on each run, so a red cannot be reproduced.
func TestOneSeedWritesTheSameFolderTwice(t *testing.T) {
	t.Parallel()
	s := Spec{Agents: 10, Days: 5, Lines: 6, Seed: 7}
	d1, _ := made(t, s)
	d2, _ := made(t, s)
	g1, err1 := Digest(d1)
	g2, err2 := Digest(d2)
	if err1 != nil || err2 != nil || g1 != g2 {
		t.Errorf("the same seed gave %q and %q (%v, %v)", g1, g2, err1, err2)
	}
	s.Seed = 8
	d3, _ := made(t, s)
	if g3, _ := Digest(d3); g3 == g1 {
		t.Error("another seed wrote the same bytes: the seed is not in the random source")
	}
}

// The folder holds the agents, days and lines asked for, as the counts say
// and as the files hold.
//
// What it costs when this fails: a perf run of a hundred agents and four
// hundred days measures a smaller fleet than it names.
func TestTheFolderHoldsTheCountsAsked(t *testing.T) {
	t.Parallel()
	s := Spec{Agents: 10, Days: 5, Lines: 6, Seed: 1}
	dir, c := made(t, s)
	want := Counts{Agents: 10, Days: 5, SpoolLines: 300, LedgerLines: 50, Transcripts: 10, Transcript: 60}
	if c != want {
		t.Errorf("counts %+v, want %+v", c, want)
	}
	for _, g := range []struct {
		glob string
		n    int
	}{{"config/*.toml", 10}, {"spool/acme/*.jsonl", 5}, {"claude/projects/acme/*.jsonl", 10}} {
		got, _ := filepath.Glob(filepath.Join(dir, g.glob))
		if len(got) != g.n {
			t.Errorf("%s: %d files, want %d", g.glob, len(got), g.n)
		}
	}
	if n := lines(t, filepath.Join(dir, "ledger", "runs.jsonl")); n != c.LedgerLines {
		t.Errorf("the ledger holds %d lines, the counts say %d", n, c.LedgerLines)
	}
	spool, _ := filepath.Glob(filepath.Join(dir, "spool", "acme", "*.jsonl"))
	total := 0
	for _, p := range spool {
		total += lines(t, p)
	}
	if total != c.SpoolLines {
		t.Errorf("the spool holds %d lines, the counts say %d", total, c.SpoolLines)
	}
}

func TestAnEmptyFleetIsRefused(t *testing.T) {
	t.Parallel()
	for _, s := range []Spec{{Days: 1, Lines: 1}, {Agents: 1, Lines: 1}, {Agents: 1, Days: 1}} {
		if _, err := Generate(isolate.TempDir(t), s); err == nil {
			t.Errorf("%+v was taken", s)
		}
	}
}
