package hook

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard"
)

const permissionAsk = `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"git add -A"}}`

// permissionDenied is the message x's PermissionRequest answer denied the
// dialog with, "" when it printed none and so left the dialog to its person.
func permissionDenied(t *testing.T, x *fixture) string {
	t.Helper()
	if x.out.Len() == 0 {
		return ""
	}
	var o struct {
		HookSpecificOutput struct {
			HookEventName string `json:"hookEventName"`
			Decision      struct {
				Behavior, Message string
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(x.out.Bytes(), &o); err != nil || o.HookSpecificOutput.HookEventName != "PermissionRequest" || o.HookSpecificOutput.Decision.Behavior != "deny" {
		t.Fatalf("not a deny of the dialog: %v %s", err, x.out.String())
	}
	return o.HookSpecificOutput.Decision.Message
}

// A permission dialog in a phase nobody watches is denied by the hook with
// the tool it asked for, not a shell command, and what to do instead, and the refusal is recorded
// beside the attention line; an attended phase leaves the dialog to its
// person; an unread phase or roster denies, since it may be unattended; and
// a session skein did not start keeps its dialog (R2).
//
// Kept for an agent of an unattended fleet that sat at a prompt nobody
// could see or answer until it expired.
//
// What it costs when this fails: an agent of the night's fleet waits at a
// dialog until a person opens its session, and its lead sees only "waiting
// on you".
func TestAnUnattendedPhaseDeniesAPermissionDialog(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "night")
	if code := x.run(EvPermissionRequest, "", permissionAsk); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if m := permissionDenied(t, x); !strings.HasPrefix(m, "skein: Bash: ") || strings.Contains(m, "git add") || !strings.Contains(m, guard.PermitWords) || !strings.Contains(m, "phase night") {
		t.Errorf("the refusal: %q", m)
	}
	if k := x.kinds(); len(k) != 2 || k[0] != "attention" || k[1] != "guard.decision" || x.events[1].Str("guard") != "permit" || x.events[1].Str("decision") != "deny" {
		t.Errorf("the lines: %v %+v", k, x.events)
	}
	y := newFixture(t, "builder-2", "building")
	if y.run(EvPermissionRequest, "", permissionAsk); permissionDenied(t, y) != "" {
		t.Error("an attended phase denied the dialog its person answers")
	}
	for name, z := range map[string]*fixture{"unread phase": newFixture(t, "builder-2", "unread"), "unread roster": newFixture(t, "builder-2", "night")} {
		if name == "unread roster" {
			z.loadErr = errAny
		}
		if z.run(EvPermissionRequest, "", permissionAsk); !strings.Contains(permissionDenied(t, z), "may be unattended") {
			t.Errorf("%s left the dialog to wait", name)
		}
	}
	none := newFixture(t, "builder-2", "night")
	none.d.Env = Env{}
	if none.run(EvPermissionRequest, "", permissionAsk); none.out.Len() != 0 {
		t.Error("a session skein did not start had its dialog answered (R2)")
	}
}

// A permission dialog left to its person is recorded with its tool and, where
// it names one, its target, so the lead told of the wait can send the agent
// another route. A shell dialog's command is not kept: it may be refused.
//
// What it costs when this fails: a command a person refused sits in skein's
// events and the lead's note.
func TestAPermissionDialogIsRecordedWithItsCall(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	x.run(EvPermissionRequest, "", permissionAsk)
	if len(x.events) != 1 || x.events[0].Kind != "attention" || x.events[0].Str("call") != "" || x.events[0].Str("tool") != "Bash" {
		t.Errorf("the attention line: %+v", x.events)
	}
	w := newFixture(t, "builder-2", "building")
	w.run(EvPermissionRequest, "", `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Write","tool_input":{"file_path":"/w/a.md"}}`)
	if len(w.events) != 1 || w.events[0].Str("call") != "Write: /w/a.md" {
		t.Errorf("a call with a target: %+v", w.events)
	}
	y := newFixture(t, "builder-2", "building")
	y.run(EvPermissionRequest, "", `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"WebFetch","tool_input":{}}`)
	if len(y.events) != 1 || y.events[0].Str("call") != "" {
		t.Errorf("a call with nothing to name: %+v", y.events)
	}
}
