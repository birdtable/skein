package read_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// A view over a record the worker fed parses a transcript's gain and
// nothing before it: the record is where the parse goes on from, and the
// view writes none of it.
//
// What it costs when this fails: every process that shows the fleet reads
// every transcript from its start, and the record the worker keeps spares
// it nothing.
func TestAViewOverAFedRecordParsesOnlyWhatWasAppended(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	rd, err := spec.WiredTranscripts()
	if err != nil {
		t.Fatal(err)
	}
	seedFormat = rd.CheckpointVersion()
	fr := spec.FactRead{Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()}
	rows := &factfake.FactRows{}
	var paths []string
	err = filepath.WalkDir(cfg.ClaudeDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".jsonl") {
			paths = append(paths, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	st := &seeder{}
	cache := rd.NewCache(st)
	for _, p := range paths {
		if _, err := cache.Read(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rows.PutFacts(bg, "acme", st.notes, nil); err != nil {
		t.Fatal(err)
	}
	hub := filepath.Join(cfg.ClaudeDir, "projects", "-acme-home-agents-hub", "11111111-1111-4111-8111-111111111111.jsonl")
	line := `{"type":"user","uuid":"aaaaaaaa-0000-4000-8000-000000000001","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"more"}}` + "\n"
	f, err := os.OpenFile(hub, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	cfg.Store, cfg.ReadBudget = read.NewHeldStore(rows, []string{"acme"}, "", fr), 20*time.Second
	r := read.New(cfg)
	defer r.Close()
	if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := r.Parsed(); got <= 0 || got > int64(len(line)) {
		t.Errorf("a status read over a fed record parsed %d bytes, want 1..%d, the %d appended", got, len(line), len(line))
	}
}

// seeder is a TranscriptStore that holds nothing and keeps each note.
type seeder struct{ notes []spec.FactNote }

func (*seeder) Resume(_ context.Context, _ fact.FileID) (fact.Held, bool, error) {
	return fact.Held{}, false, nil
}

func (s *seeder) Note(id fact.FileID, path string, from, to int64, state []byte, f fact.Facts) {
	s.notes = append(s.notes, spec.FactNote{ID: id, Path: path, From: from, To: to, State: state, Format: seedFormat, Facts: f})
}

func (*seeder) Refused(fact.FileID) bool { return false }

// seedFormat is the checkpoint format the seeder files its notes under.
var seedFormat int
