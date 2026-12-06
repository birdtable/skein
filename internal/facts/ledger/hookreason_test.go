package ledger

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// #1794: a start line carries the programs its repo's hooks need and the
// agent's PATH lacks, through the ledger and back; a start line written
// before the field reads with none and is written back as it was.
//
// What it costs when this fails: the record cannot say the agent started
// knowing its push would fail, or every line written before the field
// changes when a verifier reads it again.
func TestHookNeeds(t *testing.T) {
	t.Parallel()
	t.Run("named once, sorted, blanks out", func(t *testing.T) {
		t.Parallel()
		l := WithHookNeeds(Line{Action: Started}, []string{"task", " ", "golangci-lint", "task", ""})
		if l.HookNeeds != "golangci-lint, task" {
			t.Errorf("HookNeeds = %q, want %q", l.HookNeeds, "golangci-lint, task")
		}
		if l := WithHookNeeds(Line{Action: Started, Reason: "declared and not running"}, nil); l.HookNeeds != "" {
			t.Errorf("no program missing: HookNeeds = %q", l.HookNeeds)
		}
	})
	t.Run("a start line with it round-trips", func(t *testing.T) {
		t.Parallel()
		d := paths.Dirs{State: t.TempDir()}
		at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
		l := WithHookNeeds(Line{At: at, Project: "acme", Agent: "builder-2", Action: Started,
			Reason: "declared and not running", By: "hub"}, []string{"task"})
		if err := Append(d, l); err != nil {
			t.Fatal(err)
		}
		got, bad, err := Read(d, "acme")
		if err != nil || bad != 0 || len(got) != 1 {
			t.Fatalf("Read = %d lines, %d bad, %v", len(got), bad, err)
		}
		if got[0].HookNeeds != "task" {
			t.Errorf("read back HookNeeds = %q, want task", got[0].HookNeeds)
		}
		b, err := json.Marshal(got[0])
		if err != nil {
			t.Fatal(err)
		}
		var again Line
		if err := json.Unmarshal(b, &again); err != nil || again.HookNeeds != "task" {
			t.Errorf("written and read again: HookNeeds %q, %v", again.HookNeeds, err)
		}
		if s, err := Seal(got[0].PrevHash, got[0]); err != nil || s.Hash != got[0].Hash {
			t.Errorf("the line with hook_needs no longer seals to its hash: %v", err)
		}
	})
	t.Run("a start line without it reads as before", func(t *testing.T) {
		t.Parallel()
		n := 0
		for b := range bytes.SplitSeq(bytes.TrimSpace(fixture(t)), []byte("\n")) {
			var l Line
			if json.Unmarshal(b, &l) != nil || !Readable(l.Schema) || l.Action != Started {
				continue
			}
			n++
			if l.HookNeeds != "" {
				t.Errorf("an old start line read HookNeeds %q", l.HookNeeds)
			}
			if back, err := json.Marshal(l); err != nil || !bytes.Equal(back, b) {
				t.Errorf("an old start line written back:\n got %s\nwant %s (%v)", back, b, err)
			}
		}
		if n == 0 {
			t.Fatal("the fixture holds no start line")
		}
	})
}
