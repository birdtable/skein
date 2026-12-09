package read_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/view/read"
)

// After a round of the fleet's worker, a status read parses only what the
// transcripts gained since that round: the view resumes each one from the
// worker's record, as the cache's parsed bytes show. The view puts nothing
// in the record.
//
// What it costs when this fails: every status read parses each agent's
// transcript from its start, or a second writer feeds the record beside
// the worker.
func TestAStatusReadAfterARoundParsesOnlyTheGain(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := benchConfig(t, 3, 2)
	rd, err := spec.WiredTranscripts()
	if err != nil {
		t.Fatal(err)
	}
	fr := spec.FactRead{Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()}
	rows := &factfake.FactRows{}

	round := cfg
	feeder := factfake.Feeder{Rows: rows, Fleet: "acme", Machine: "box", Read: fr}
	round.Store = feeder
	if _, err := read.New(round).Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	puts := feeder.PutCount()
	if puts == 0 {
		t.Fatal("the worker's round put nothing in the record: the test reads nothing from it")
	}
	gain := grow(t, filepath.Join(cfg.ClaudeDir, "projects", "-bench-home-agents-hub"))

	view := cfg
	view.Store = read.NewFactsStore(rows, func() []string { return []string{"acme"} }, "box", fr)
	r := read.New(view)
	defer r.Close()
	if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := r.Parsed(); got != gain {
		t.Errorf("a status read after the round parsed %d bytes, want %d, what hub's transcript gained", got, gain)
	}
	if n := feeder.PutCount(); n != puts {
		t.Errorf("the view put in the record: %d puts after the round's %d", n, puts)
	}
}

// grow appends to the newest transcript in dir a copy of its last line,
// and is the bytes it gained.
func grow(t *testing.T, dir string) int64 {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var path string
	var newest time.Time
	for _, e := range ents {
		fi, err := e.Info()
		if err == nil && filepath.Ext(e.Name()) == ".jsonl" && fi.ModTime().After(newest) {
			path, newest = filepath.Join(dir, e.Name()), fi.ModTime()
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(bytes.TrimRight(b, "\n"), []byte("\n"))
	last := append(bytes.TrimRight(slices.Clone(lines[len(lines)-1]), "\n"), '\n')
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(last); err != nil {
		t.Fatal(err)
	}
	return int64(len(last))
}
