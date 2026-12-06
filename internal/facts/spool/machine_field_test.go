package spool

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// legacyDay is the spool day file the v0.2.1 binary wrote (scripts/legacy-fixture), a
// real line from before the machine field.
const legacyDay = "../../tooling/acceptance/testdata/legacy/v0.2.1/skein/acme/events/2026-01-01.jsonl"

// A new line carries the machine that wrote it, and a line from before the field reads
// as this machine's, said at read time and never written back to the file.
//
// What it costs when this fails: a replica holding several machines' lines cannot tell
// whose a line is, or reading an old day rewrites what the old binary wrote.
func TestMachineField(t *testing.T) {
	t.Parallel()
	old, err := os.ReadFile(legacyDay)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(old, []byte(`"machine"`)) {
		t.Fatalf("the fixture is not from before the field: %s", old)
	}
	root := isolate.TempDir(t)
	d := paths.Dirs{State: filepath.Join(root, "skein")}
	dir, err := Dir(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	day := filepath.Join(dir, "2026-01-01.jsonl")
	if err := os.WriteFile(day, old, 0o600); err != nil {
		t.Fatal(err)
	}
	from, to := at.AddDate(0, 0, -400), at
	r, err := Between(d, "acme", from, to.AddDate(0, 0, 0))
	if err != nil || len(r.Unread) != 0 {
		t.Fatalf("read the old day: %v %v", err, r.Unread)
	}
	if len(r.Events) != 1 || r.Events[0].Machine != LocalMachine() {
		t.Fatalf("the old line reads as %+v, want machine %q", r.Events, LocalMachine())
	}
	if got, err := os.ReadFile(day); err != nil || !bytes.Equal(got, old) {
		t.Fatalf("reading rewrote the old day: %v\n%s\nwant\n%s", err, got, old)
	}

	if err := Append(d, Event{Kind: TurnStart, Src: "hook", Project: "acme", TS: at}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Day(dir, at))
	if err != nil {
		t.Fatal(err)
	}
	if want := `"machine":"` + LocalMachine() + `"`; !strings.Contains(string(b), want) {
		t.Fatalf("a new line lacks %s: %s", want, b)
	}
	e, err := Parse(bytes.TrimSpace(b))
	if err != nil || e.Machine != LocalMachine() {
		t.Fatalf("a new line parses to %+v, %v", e, err)
	}
	// A line that names its machine keeps it.
	e, err = Parse([]byte(`{"v":1,"id":"x","ts":"2026-01-01T00:00:00Z","machine":"box","kind":"turn.start","src":"hook"}`))
	if err != nil || e.Machine != "box" {
		t.Fatalf("a named machine reads as %+v, %v", e, err)
	}
	// A machine that is not a string is a torn line, never a panic.
	if _, err := Parse([]byte(`{"v":1,"id":"x","ts":"2026-01-01T00:00:00Z","machine":7,"kind":"turn.start","src":"hook"}`)); err == nil {
		t.Fatal("a machine as a number parsed")
	}
}
