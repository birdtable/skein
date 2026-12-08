package hook

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A hook of the contract version its launch carries goes on as it did; one of
// another version drops the event, records contract.mismatch with both
// versions, and exits 0, and a closed guard refuses instead: a hook that
// only records fails open, and a guard that can't run refuses.
//
// What it costs when this fails: a host whose plugin is a release behind
// keeps recording events the engine reads wrongly, or silently refuses
// nothing, and no one can tell why.
func TestAHookOfAnotherContractVersionRefusesTheEvent(t *testing.T) {
	same := strconv.Itoa(brief.Contract)
	other := strconv.Itoa(brief.Contract + 1)
	turn := `{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/w"}`
	bash := `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/w","tool_name":"Bash","tool_input":{"command":"git push"}}`

	x := newFixture(t, "builder-1", "building")
	x.d.Env.Contract = same
	if code := x.run("UserPromptSubmit", "", turn); code != 0 || strings.Contains(strings.Join(x.kinds(), " "), spec.SpoolContractMismatch) || len(x.events) != 1 {
		t.Errorf("a matching version: exit %d, kinds %v", code, x.kinds())
	}

	x = newFixture(t, "builder-1", "building")
	x.d.Env.Contract = other
	if code := x.run("UserPromptSubmit", "", turn); code != 0 {
		t.Errorf("a recording hook fails open: exit %d", code)
	}
	if len(x.events) != 1 || x.events[0].Kind != spec.SpoolContractMismatch {
		t.Fatalf("want one contract.mismatch, got %v", x.kinds())
	}
	d := x.events[0].Data
	if d["brief"] != other || d["binary"] != same || !strings.Contains(d["line"].(string), other) || !strings.Contains(d["line"].(string), same) {
		t.Errorf("the line names both versions: %v", d)
	}

	x = newFixture(t, "builder-1", "building")
	x.d.Env.Contract = other
	code := x.run("PreToolUse", GuardGate, bash)
	if out := x.out.String() + x.err.String(); !strings.Contains(out, "contract mismatch") || (code != 0 && code != 2) {
		t.Errorf("a closed guard refuses: exit %d, %q", code, out)
	}

	x = newFixture(t, "builder-1", "building")
	if code := x.run("UserPromptSubmit", "", turn); code != 0 || len(x.events) != 1 || x.events[0].Kind == spec.SpoolContractMismatch {
		t.Errorf("a launch that did not say is not compared: exit %d, %v", code, x.kinds())
	}
}

// How each guard fails, as a table: each hook entry against each store it
// can fail on. The recording entry exits 0 and prints nothing whatever went
// wrong. A closed guard, the ask guard and the gate, refuses on a store it
// reads and could not, naming that store and the error; on a store it does
// not read (the spool it records to, the binding) it answers as it does with
// every store read.
//
// What it costs when this fails: a hook that only records blocks or chatters
// into the session when a disk fills, or a guard that could not read the
// phase lets a push through in a phase that holds it.
func TestEveryEntryFailsAsR9Says(t *testing.T) {
	push := bash("git push origin skein/builder-2")
	entries := []struct {
		name, guard, payload string
		// refuses is what a refusal names, by the failure that causes it;
		// a failure not here leaves the entry's answer as it is with none
		refuses map[string]string
	}{
		{name: "the recording entry", payload: push},
		{name: "the ask guard", guard: GuardAsk, payload: ask, refuses: map[string]string{
			failProject: "the roster could not be read",
			failPhase:   "the phase could not be read",
			failStdin:   "the hook's payload could not be read",
		}},
		{name: "the gate", guard: GuardGate, payload: push, refuses: map[string]string{
			failProject: "the roster could not be read",
			failPhase:   "the phase could not be read",
			failStdin:   "the hook's payload could not be read",
		}},
	}
	for _, e := range entries {
		well := newFixture(t, "builder-2", "building")
		if code := well.run("PreToolUse", e.guard, e.payload); code != 0 || denied(t, well) != "" {
			t.Fatalf("%s with every store read: exit %d, %q", e.name, code, well.out.String())
		}
		for _, f := range failures {
			t.Run(e.name+", "+f, func(t *testing.T) {
				x := newFixture(t, "builder-2", "building")
				why := "the " + f + " for this test"
				code := x.run("PreToolUse", e.guard, x.broken(f, why, e.payload))
				said := fmt.Sprintf("exit %d, stdout %q, stderr %q", code, x.out.String(), x.err.String())
				if e.guard == "" {
					if code != 0 || x.out.Len() != 0 || x.err.Len() != 0 {
						t.Errorf("a recording hook fails open and says nothing: %s", said)
					}
					return
				}
				unread, refuses := e.refuses[f]
				reason := denied(t, x)
				switch {
				case code != 0:
					t.Errorf("a refusal is a deny Claude reads, exit 0: %s", said)
				case !refuses && reason != "":
					t.Errorf("a store the guard does not read changed its answer: %s", said)
				case refuses && !strings.Contains(reason, unread):
					t.Errorf("the refusal does not say %q: %s", unread, said)
				case refuses && f != failStdin && !strings.Contains(reason, why):
					t.Errorf("the refusal does not give the error, %q: %s", why, said)
				}
			})
		}
	}
}
