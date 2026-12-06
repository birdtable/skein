package guard

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/phase"
)

// In an unattended phase a question to a person is refused to every agent
// the phase's ask list leaves out, by name or by kind, opening with the
// unattended reason as the caller hands it in; an attended phase, or none, lets
// it through; and an unread payload, roster or state refuses, and a state
// with no table, since
// a guard that cannot decide fails closed. The hook's own test holds what
// it prints, the reason word for word in its goldens.
//
// Kept for G-073 (the ask guard in an unattended phase) and R9 (it fails
// closed).
//
// What it costs when this fails: a builder asks the operator at 02:00, sits
// at the dialog until morning, and every message its lead sends waits.
func TestTheAskGuardDeniesInAnUnattendedPhaseAndFailsClosed(t *testing.T) {
	const words = "unattended run: ask your lead."
	night := phase.State{Known: true, Name: "night", Decision: "AC-14", Unattended: true, Ask: []string{"hub", "lead"}}
	building := phase.State{Known: true, Name: "building", Decision: "AC-11"}
	unread := errors.New("git fetch: could not read from remote repository")
	for _, c := range []struct {
		name       string
		in         AskInput
		deny, held bool
		says       string
	}{
		{"a builder at night", AskInput{Agent: "builder-2", Kind: "builder", Configured: true, State: night}, true, false, "(skein: phase night, AC-14)"},
		{"the hub at night, by name", AskInput{Agent: "hub", Configured: true, State: night}, false, true, "phase night lets hub ask"},
		{"a lead at night, by kind", AskInput{Agent: "shop-lead", Kind: "lead", Configured: true, State: night}, false, true, "lets shop-lead ask"},
		{"a builder while building", AskInput{Agent: "builder-2", Kind: "builder", Configured: true, State: building}, false, false, "phase building lets"},
		{"no [phase]", AskInput{Agent: "builder-2"}, false, false, ""},
		{"a state with no table", AskInput{Agent: "builder-2", Configured: true, State: phase.State{Name: "night", Decision: "AC-14"}}, true, false, "(skein: phase night, AC-14)"},
		{"an unread phase", AskInput{Agent: "builder-2", Configured: true, StateErr: unread}, true, false, "the phase could not be read"},
		{"an unread roster", AskInput{Agent: "builder-2", Roster: errors.New("skein.toml:3: bad"), Configured: true, State: building}, true, false, "the roster could not be read"},
		{"an unread payload", AskInput{Payload: errors.New("invalid character")}, true, false, "the hook's payload could not be read"},
	} {
		c.in.Words = words
		if c.in.Payload == nil {
			c.in.Tool = AskTool
		}
		v := Ask(c.in)
		if v.Deny != c.deny || v.Held != c.held || !strings.Contains(v.Reason, c.says) {
			t.Errorf("%s: %+v, want deny %v held %v saying %q", c.name, v, c.deny, c.held, c.says)
		}
		if c.deny && !strings.HasPrefix(v.Reason, words+" (skein: ") {
			t.Errorf("%s: the refusal is not the unattended reason: %q", c.name, v.Reason)
		}
	}
	// another tool is no question, whatever the phase
	if v := Ask(AskInput{Tool: "Bash", Agent: "builder-2", Configured: true, State: night}); v != (Decision{}) {
		t.Errorf("a Bash call at night: %+v", v)
	}
}
