package cause

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

// Every step has one cause: a person's prompt and a peer's message are the
// agent's work, an inbox note, a wake-forced turn, the brief, a refusal and a
// hook's or a command's output are the engine's under their ref, and a team
// hook's output is the team's under its name, whatever started the step
// (12.1 principle 8).
//
// What it costs when this fails: skein's own notes and wakes are billed as
// the agent's work, and the overhead budget (budgets.skein_overhead) reads
// low while the engine eats the turns.
func TestCause(t *testing.T) {
	for _, c := range []struct {
		name string
		step contract.Step
		want string
	}{
		{"a human prompt", contract.Step{Origin: contract.OriginHuman}, "work"},
		{"a peer's message", contract.Step{Origin: contract.OriginPeer}, "work"},
		{"a scheduled prompt", contract.Step{Origin: contract.OriginScheduled}, "work"},
		{"an inbox note", contract.Step{Origin: contract.OriginSystem, Engine: contract.RefNote}, "engine:note"},
		{"a wake-forced turn", contract.Step{Origin: contract.OriginSystem, Engine: contract.RefWake}, "engine:wake"},
		{"the brief", contract.Step{Origin: contract.OriginSystem, Engine: contract.RefBrief}, "engine:brief"},
		{"a refusal", contract.Step{Origin: contract.OriginSystem, Engine: contract.RefRefusal}, "engine:refusal"},
		{"a hook's output", contract.Step{Origin: contract.OriginSystem, Engine: "hook:SessionStart"}, "engine:hook:SessionStart"},
		{"skein status read", contract.Step{Origin: contract.OriginHuman, Engine: "cli:status"}, "engine:cli:status"},
		{"a team hook's output", contract.Step{Origin: contract.OriginSystem, TeamHook: "lint-on-save"}, "team:hook:lint-on-save"},
		{"a team hook beside an engine ref", contract.Step{Origin: contract.OriginSystem, Engine: contract.RefNote, TeamHook: "lint-on-save"}, "team:hook:lint-on-save"},
	} {
		got := Of(c.step)
		if got.String() != c.want || got.Unread {
			t.Errorf("%s: %s (unread %v), want %s", c.name, got, got.Unread, c.want)
		}
	}
}

// A step whose origin skein does not know is the agent's work marked
// unread, never the engine's; so is an engine ref outside the list,
// or a hook or command ref with no name (what could not be read is
// unread, never a guess).
//
// What it costs when this fails: a runtime's new origin word, or a feeder's
// typo, is charged to skein, and the overhead report blames the engine for
// turns it never forced.
func TestUnknownOriginIsUnread(t *testing.T) {
	for _, s := range []contract.Step{
		{Origin: "teleport"},
		{},
		{Origin: contract.OriginSystem, Engine: "nudge"},
		{Origin: contract.OriginSystem, Engine: "hook:"},
		{Origin: contract.OriginSystem, Engine: "cli:"},
	} {
		got := Of(s)
		if got.Kind != contract.KindWork || got.Ref != "" || !got.Unread {
			t.Errorf("%+v: %+v, want work marked unread", s, got)
		}
	}
}
