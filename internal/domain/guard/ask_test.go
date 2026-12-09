package guard

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/phase"
)

// In an unattended phase a question to a person is refused to every agent
// the phase's ask list leaves out, by name or by kind, opening with the
// unattended reason as the caller hands it in. One the list lets ask, and
// one from an agent with no lead, is recorded instead, refused with the
// recorded words so the agent goes on, unless the agent's ask mode is block
// and the list lets it ask, when it waits. An attended phase, or none, lets
// it through; and an unread payload, roster or state refuses, and a state
// with no table, since a guard that cannot decide fails closed. The hook's
// own test holds what it prints.
//
// Kept for G-073 (the ask guard in an unattended phase) and R9 (it fails
// closed).
//
// What it costs when this fails: a builder asks the operator at 02:00, sits
// at the dialog until morning, and every message its lead sends waits; or
// the hub does, and the whole night run waits behind it.
func TestTheAskGuardDeniesInAnUnattendedPhaseAndFailsClosed(t *testing.T) {
	const words, recorded = "unattended run: ask your lead.", "unattended run: recorded, go on."
	night := phase.State{Known: true, Name: "night", Decision: "AC-14", Unattended: true, Ask: []string{"hub", "lead"}}
	building := phase.State{Known: true, Name: "building", Decision: "AC-11"}
	unread := errors.New("git fetch: could not read from remote repository")
	for _, c := range []struct {
		name               string
		in                 AskInput
		deny, held, record bool
		says               string
	}{
		{"a builder at night", AskInput{Agent: "builder-2", Kind: "builder", Configured: true, State: night}, true, false, false, "(skein: phase night, AC-14)"},
		{"the hub at night, by name", AskInput{Agent: "hub", Configured: true, State: night, NoLead: true}, true, true, true, recorded + " (skein: phase night, AC-14)"},
		{"a lead at night, by kind", AskInput{Agent: "shop-lead", Kind: "lead", Configured: true, State: night}, true, true, true, recorded},
		{"the hub at night, its ask mode block", AskInput{Agent: "hub", Configured: true, State: night, NoLead: true, Block: true}, false, true, false, "phase night lets hub ask, and its ask mode is block"},
		{"a builder with no lead at night", AskInput{Agent: "builder-2", Kind: "builder", Configured: true, State: night, NoLead: true}, true, true, true, recorded},
		{"a builder with no lead at night, block", AskInput{Agent: "builder-2", Kind: "builder", Configured: true, State: night, NoLead: true, Block: true}, true, true, true, recorded},
		{"a builder while building", AskInput{Agent: "builder-2", Kind: "builder", Configured: true, State: building}, false, false, false, "phase building lets"},
		{"the hub while building", AskInput{Agent: "hub", Configured: true, State: building, NoLead: true}, false, false, false, "phase building lets hub ask"},
		{"no [phase]", AskInput{Agent: "builder-2"}, false, false, false, ""},
		{"a state with no table", AskInput{Agent: "builder-2", Configured: true, State: phase.State{Name: "night", Decision: "AC-14"}, NoLead: true}, true, false, false, "(skein: phase night, AC-14)"},
		{"an unread phase", AskInput{Agent: "builder-2", Configured: true, StateErr: unread, NoLead: true}, true, false, false, "the phase could not be read"},
		{"an unread roster", AskInput{Agent: "builder-2", Roster: errors.New("skein.toml:3: bad"), Configured: true, State: building}, true, false, false, "the roster could not be read"},
		{"an unread payload", AskInput{Payload: errors.New("invalid character")}, true, false, false, "the hook's payload could not be read"},
	} {
		c.in.Words, c.in.Recorded = words, recorded
		if c.in.Payload == nil {
			c.in.Tool = AskTool
		}
		v := Ask(c.in)
		if v.Deny != c.deny || v.Held != c.held || v.Record != c.record || !strings.Contains(v.Reason, c.says) {
			t.Errorf("%s: %+v, want deny %v held %v record %v saying %q", c.name, v, c.deny, c.held, c.record, c.says)
		}
		want := words + " (skein: "
		if c.record {
			want = recorded + " (skein: "
		}
		if c.deny && !strings.HasPrefix(v.Reason, want) {
			t.Errorf("%s: the refusal does not open with %q: %q", c.name, want, v.Reason)
		}
	}
	// another tool is no question, whatever the phase
	if v := Ask(AskInput{Tool: "Bash", Agent: "builder-2", Configured: true, State: night}); v != (Decision{}) {
		t.Errorf("a Bash call at night: %+v", v)
	}
}
