package noloss

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A v0.2.1 state folder's runs.jsonl is left as it was: this build keeps
// its ledger in the wired Book, never in the file, so the lines a v0.2
// binary wrote are neither read nor added to, and the folder loses nothing
// (R5).
//
// What it costs when this fails: a migrated folder's old log is rewritten,
// or is read as the ledger an older skein kept.
func TestTheV021LogIsLeftAsItWas(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t)
	d := paths.Dirs{State: dir}
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, reason := range []string{"first line of this build", "second line of this build"} {
		l := ledger.Line{At: at, Project: "acme", Agent: "hub", Action: "upgraded", Reason: reason}
		if err := ledger.Append(d, l); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Join(dir, "runs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(filepath.Join(fixture, "runs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, old) {
		t.Errorf("the fixture's runs.jsonl was written to:\n%s", got)
	}
	lines, _, err := ledger.Read(d, "acme")
	if err != nil || len(lines) != 2 || lines[0].Seq != 1 || lines[0].PrevHash != ledger.Genesis {
		t.Errorf("the book holds %+v (%v), want this build's two lines, chained from Genesis", lines, err)
	}
	diffs, err := Compare(fixture, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 0 {
		t.Errorf("the folder lost something: %v", diffs)
	}
}
