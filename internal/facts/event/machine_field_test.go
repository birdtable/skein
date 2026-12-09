package event

import (
	"strings"
	"testing"
)

// A new event carries the machine that sent it, and a line that names no
// machine is refused like any malformed line, never taken for this
// machine's.
//
// What it costs when this fails: a database holding several machines'
// events cannot tell whose an event is.
func TestMachineField(t *testing.T) {
	t.Parallel()
	b, err := Encode(filled(Event{Kind: TurnStart, Src: "hook", Project: "acme", TS: moment()}))
	if err != nil {
		t.Fatal(err)
	}
	if want := `"machine":"` + LocalMachine() + `"`; !strings.Contains(string(b), want) {
		t.Fatalf("a new event lacks %s: %s", want, b)
	}
	if _, err := Parse([]byte(`{"v":1,"id":"x","ts":"2026-01-01T00:00:00Z","kind":"turn.start","src":"hook"}`)); err == nil {
		t.Fatal("a line that names no machine parsed")
	}
	// An event that names its machine keeps it.
	e, err := Parse([]byte(`{"v":1,"id":"x","ts":"2026-01-01T00:00:00Z","machine":"box","kind":"turn.start","src":"hook"}`))
	if err != nil || e.Machine != "box" {
		t.Fatalf("a named machine reads as %+v, %v", e, err)
	}
	// A machine that is not a string is a torn line, never a panic.
	if _, err := Parse([]byte(`{"v":1,"id":"x","ts":"2026-01-01T00:00:00Z","machine":7,"kind":"turn.start","src":"hook"}`)); err == nil {
		t.Fatal("a machine as a number parsed")
	}
}
