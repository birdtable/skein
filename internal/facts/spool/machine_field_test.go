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

// A new line carries the machine that wrote it.
//
// What it costs when this fails: a replica holding several machines' lines cannot tell
// whose a line is.
func TestMachineField(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	d := paths.Dirs{State: filepath.Join(root, "skein")}
	dir, err := Dir(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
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
