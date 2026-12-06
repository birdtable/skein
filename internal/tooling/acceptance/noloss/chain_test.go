package noloss

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A v0.2.1 state folder that this build appends to keeps the lines a v0.2
// binary wrote byte for byte, starts the chain at seq 1 onto Genesis, and
// verifies: the four lines before the chain are counted as Unchained and are
// no failure (#2797, 12.7, R5).
//
// What it costs when this fails: a migrated folder's log either loses the
// lines it came with or no longer verifies, and the first chained
// generation on main is not the one a person upgrades into.
func TestTheUpgradedV021LogChainsAndVerifies(t *testing.T) {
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

	runs := filepath.Join(dir, ledger.FileName)
	got, err := os.ReadFile(runs)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(filepath.Join(fixture, ledger.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, old) {
		t.Errorf("the fixture's lines are not the copy's first lines, byte for byte:\n%s", got)
	}

	f, err := os.Open(runs)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rep, err := ledger.Verify(f)
	if err != nil {
		t.Fatal(err)
	}
	if rep.First != nil {
		t.Fatalf("the log fails at line %d, seq %d: %s", rep.First.Line, rep.First.Seq, rep.First.Kind)
	}
	if rep.Unchained != 4 || rep.Lines != 6 {
		t.Errorf("Verify read %d lines, %d unchained; want 6 and 4", rep.Lines, rep.Unchained)
	}

	var added []ledger.Line
	for b := range bytes.SplitSeq(bytes.TrimSuffix(got[len(old):], []byte("\n")), []byte("\n")) {
		var l ledger.Line
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		added = append(added, l)
	}
	if len(added) != 2 {
		t.Fatalf("%d lines were appended, want 2", len(added))
	}
	if added[0].Seq != 1 || added[0].PrevHash != ledger.Genesis {
		t.Errorf("the first appended line is seq %d on prev_hash %q, want 1 on Genesis", added[0].Seq, added[0].PrevHash)
	}
	if added[1].Seq != 2 || added[1].PrevHash != added[0].Hash {
		t.Errorf("the second appended line is seq %d on prev_hash %q, want 2 on %q", added[1].Seq, added[1].PrevHash, added[0].Hash)
	}
	if rep.Head != added[1].Hash {
		t.Errorf("Verify's head is %q, want the second line's hash %q", rep.Head, added[1].Hash)
	}

	diffs, err := Compare(fixture, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 0 {
		t.Errorf("the folder lost something beyond runs.jsonl appended to: %v", diffs)
	}
}
