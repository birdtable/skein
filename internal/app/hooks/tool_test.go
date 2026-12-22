package hooks_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// #944 (G-507, #285): ToolBefore records the step first, whatever answers
// the call; a Bash call under a [jobs] glob is denied with the slot's own
// words, recorded with the reason that names the wrapper; an edge guard that
// answers stops the slot being asked; and a call the slot lets go, or a
// tool that is not Bash, is the step alone.
//
// What it costs when this fails: a denied heavy run leaves no step on the
// spool, so the report counts a refusal with no call behind it, or the
// report's "Guard refusals" shows a deny with nothing after it.
func TestToolBefore(t *testing.T) {
	t.Parallel()
	deny := `{"hookSpecificOutput":{"permissionDecisionReason":"skein: npm test needs the slot. Run it as: skein job heavy-test -- npm test"}}`
	jobs := func(cmd string) ([]byte, bool) { return []byte(deny), cmd == "npm test" }
	for _, c := range []struct {
		name     string
		in       spec.Event
		jobs     func(string) ([]byte, bool)
		guard    bool
		out      string
		answered bool
		kinds    []string
	}{
		{"a heavy run", spec.Event{Tool: hooks.ToolBash, Command: "npm test"}, jobs, false, deny, true, []string{event.ToolBefore, event.GuardDecision}},
		{"a run the slot lets go", spec.Event{Tool: hooks.ToolBash, Command: "ls"}, jobs, false, "", true, []string{event.ToolBefore}},
		{"a guard that answers first", spec.Event{Tool: hooks.ToolBash, Command: "npm test"}, jobs, true, "", true, []string{event.ToolBefore}},
		{"no slot on the machine", spec.Event{Tool: hooks.ToolBash, Command: "npm test"}, nil, false, "", true, []string{event.ToolBefore}},
		{"another tool", spec.Event{Tool: "SendMessage"}, jobs, false, "", false, []string{event.ToolBefore}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var lines []event.Event
			d := hooks.Deps{Runtime: "claude", Env: hooks.Env{Project: "acme", Agent: "builder-2"}, Jobs: c.jobs,
				Record: func(_ paths.Dirs, e event.Event) error { lines = append(lines, e); return nil }}
			c.in.Kind = hooks.EvPreToolUse
			out, answered := hooks.ToolBefore(t.Context(), c.in, d, func(spec.Event) bool { return c.guard })
			if string(out) != c.out || answered != c.answered {
				t.Errorf("out %q answered %v, want %q %v", out, answered, c.out, c.answered)
			}
			var kinds []string
			for _, l := range lines {
				kinds = append(kinds, l.Kind)
			}
			if !reflect.DeepEqual(kinds, c.kinds) {
				t.Fatalf("spool lines %v, want %v", kinds, c.kinds)
			}
			if len(lines) == 2 {
				if r, _ := lines[1].Data["reason"].(string); lines[1].Data["guard"] != "job" || !strings.Contains(r, "Run it as: skein job heavy-test -- npm test") {
					t.Errorf("the job deny's line: %v", lines[1].Data)
				}
			}
			if lines[0].Data["tool"] != c.in.Tool {
				t.Errorf("the step's line: %v", lines[0].Data)
			}
		})
	}
}

// A shell call may yet be refused by a permission rule, and what the rule
// guards is in its command, so no step's line holds any of it, whichever
// shell tool made it.
//
// What it costs when this fails: a secret the rule kept from running sits in
// skein's events, its exports and the stall note to a lead.
func TestToolBeforeKeepsNoCommandText(t *testing.T) {
	t.Parallel()
	const planted = "acme-planted-word"
	for _, tool := range []string{"Bash", "PowerShell", "Monitor"} {
		var lines []event.Event
		d := hooks.Deps{Runtime: "claude", Env: hooks.Env{Project: "acme", Agent: "builder-2"},
			Record: func(_ paths.Dirs, e event.Event) error { lines = append(lines, e); return nil }}
		hooks.ToolBefore(t.Context(), spec.Event{Kind: hooks.EvPreToolUse, Tool: tool, Command: "post " + planted}, d, nil)
		if b, err := json.Marshal(lines); err != nil || len(lines) != 1 || strings.Contains(string(b), planted) {
			t.Errorf("%s: the step's lines hold the command: %s (%v)", tool, b, err)
		}
	}
}
