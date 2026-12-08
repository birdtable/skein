package event

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// legacyDay is a day file the v0.2.1 binary wrote (scripts/legacy-fixture), a
// real line from before the machine field.
const legacyDay = "../../tooling/acceptance/testdata/legacy/v0.2.1/skein/acme/events/2026-01-01.jsonl"

// A new event carries the machine that sent it, and a line from before the
// field reads as this machine's, said at read time.
//
// What it costs when this fails: a database holding several machines'
// events cannot tell whose an event is.
func TestMachineField(t *testing.T) {
	t.Parallel()
	old, err := os.ReadFile(legacyDay)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(old, []byte(`"machine"`)) {
		t.Fatalf("the fixture is not from before the field: %s", old)
	}
	e, err := Parse(bytes.TrimSpace(old))
	if err != nil || e.Machine != LocalMachine() {
		t.Fatalf("the old line reads as %+v, %v; want machine %q", e, err, LocalMachine())
	}
	b, err := Encode(filled(Event{Kind: TurnStart, Src: "hook", Project: "acme", TS: moment()}))
	if err != nil {
		t.Fatal(err)
	}
	if want := `"machine":"` + LocalMachine() + `"`; !strings.Contains(string(b), want) {
		t.Fatalf("a new event lacks %s: %s", want, b)
	}
	// An event that names its machine keeps it.
	e, err = Parse([]byte(`{"v":1,"id":"x","ts":"2026-01-01T00:00:00Z","machine":"box","kind":"turn.start","src":"hook"}`))
	if err != nil || e.Machine != "box" {
		t.Fatalf("a named machine reads as %+v, %v", e, err)
	}
	// A machine that is not a string is a torn line, never a panic.
	if _, err := Parse([]byte(`{"v":1,"id":"x","ts":"2026-01-01T00:00:00Z","machine":7,"kind":"turn.start","src":"hook"}`)); err == nil {
		t.Fatal("a machine as a number parsed")
	}
}
