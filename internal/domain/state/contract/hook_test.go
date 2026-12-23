package contract

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A session's note says its last call was refused while the turn that ended
// on it is its newest, and no longer once a tool has run.
//
// What it costs when this fails: status shows a seat stopped by a refusal as
// plain idle, or keeps the note on one that has gone on working.
func TestRefusedNoteLastsUntilAToolRuns(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	h := HookReading{Turn: HookTurnEnd, TurnAt: at, Tool: at.Add(-time.Second),
		Refused: &spec.RefusedCall{Tool: "Bash", Rule: "acme-rule", At: at}}
	if got, want := h.RefusedNote(), "its last call was refused, 09:00Z (Bash; acme-rule)"; got != want {
		t.Errorf("the note is %q, want %q", got, want)
	}
	since, running, none := h, h, h
	since.Tool = at.Add(time.Second)
	running.Turn = ""
	none.Refused = nil
	for name, r := range map[string]*HookReading{"a tool since": &since, "no turn end": &running, "none refused": &none, "no reading": nil} {
		if got := r.RefusedNote(); got != "" {
			t.Errorf("%s: the note is %q", name, got)
		}
	}
}
