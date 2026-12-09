package claude

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/runtimetest"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// notCovered is the capabilities no fixture here produces, each with why.
// The suite is held to exactly this list: a capability that gains a fixture
// leaves it, and one that is missing and not listed is a fault.
func notCovered() map[spec.Capability]string {
	return map[spec.Capability]string{
		spec.CapBriefAfterCompact: "SessionStart firing again after a compaction is Claude's own, and only a live session compacts",
		spec.CapAccount:           "off, and the adapter has no call the runtime refuses with its reason: the account is read outside it",
	}
}

// has is a fixture that passes when out holds every want.
func has(what string, out string, want ...string) error {
	for _, w := range want {
		if !strings.Contains(out, w) {
			return fmt.Errorf("%s: %q does not hold %q", what, out, w)
		}
	}
	return nil
}

// encoded is what Encode writes for event and r.
func encoded(event string, r spec.Reply) (string, error) {
	var b bytes.Buffer
	err := Encode(event, r, &b)
	return b.String(), err
}

// rungOf is the rung of the ladder a derived state came from, and an error
// for one that no rung gave: a source that is none of the ladder's is unread
// here, never a rung (R5).
func rungOf(d contract.Derived) (spec.StatusRung, error) {
	switch d.Source {
	case contract.SourceHook:
		return spec.RungHooks, nil
	case spec.SourceList:
		return spec.RungStream, nil
	}
	return "", fmt.Errorf("state %q came from source %q, which is no rung", d.State, d.Source)
}

// compatListed is the three entries of the 2.1.304 fixture, read as the
// adapter reads a list.
func compatListed() ([]Listed, error) {
	b, err := os.ReadFile(filepath.Join("testdata", "compat", "2.1.304.json"))
	if err != nil {
		return nil, err
	}
	l, _, err := ParseAgents(b)
	if err == nil && len(l) != 3 {
		err = fmt.Errorf("%d entries read, want 3", len(l))
	}
	return l, err
}

// hookRung is the hook events' rung: a session's last hook event, read as the
// state derives it first.
func hookRung() (spec.StatusRung, error) {
	l, err := compatListed()
	if err != nil {
		return "", err
	}
	rd := l[0].read("")
	d := state.Derive(state.Facts{Record: &rd, Alive: spec.Yes, Hook: &contract.HookReading{Session: rd.Record.SessionID, Kind: contract.HookTurnStart}})
	return rungOf(d)
}

// listRung is the list's rung: claude agents --json, with no hook event read.
func listRung() (spec.StatusRung, error) {
	l, err := compatListed()
	if err != nil {
		return "", err
	}
	return rungOf(derived(l[0]))
}

// failingWriter is a stream that cannot be written.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

// capsCase is Claude's declaration and a fixture for each capability, each
// run through the adapter's own code and none through a live claude.
func capsCase() runtimetest.CapsCase {
	c := &Claude{}
	start := func(s spec.StartSpec) (spec.Command, error) {
		s.Agent, s.SessionID = "builder", sid
		return c.Start(s)
	}
	reply := func(event string, r spec.Reply, want ...string) runtimetest.Fixture {
		return func() error {
			out, err := encoded(event, r)
			if err != nil {
				return err
			}
			return has(event, out, want...)
		}
	}
	listed := compatListed
	return runtimetest.CapsCase{
		Runtime:  "claude",
		Declared: Declared(),
		Ladder: []runtimetest.RungFixture{
			hookRung,
			listRung,
		},
		Fixtures: map[spec.Capability]runtimetest.Fixture{
			spec.CapStatus: func() error {
				l, err := listed()
				if err != nil {
					return err
				}
				for _, e := range l {
					if d := derived(e); d.State == contract.Unknown {
						return fmt.Errorf("session %s reads as unknown", e.Record.SessionID)
					}
				}
				return nil
			},
			spec.CapWaiting: func() error {
				l, err := listed()
				if err != nil {
					return err
				}
				if d := derived(l[1]); d.State != contract.WaitingOnYou {
					return fmt.Errorf("a waiting entry reads as %s", d.State)
				}
				return nil
			},
			spec.CapSessionID: func() error {
				cmd, err := start(spec.StartSpec{})
				if err != nil || !slices.Contains(cmd.Argv, "--session-id") || !slices.Contains(cmd.Argv, sid) {
					return fmt.Errorf("the start line %q does not carry the minted id (%w)", cmd.Argv, err)
				}
				return nil
			},
			spec.CapResume: func() error {
				cmd, err := c.Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "builder"})
				if err != nil || !slices.Contains(cmd.Argv, "--resume") || !slices.Contains(cmd.Argv, sid) {
					return fmt.Errorf("the resume line %q does not name the session (%w)", cmd.Argv, err)
				}
				return nil
			},
			spec.CapBrief:        reply(eventSessionStart, spec.Reply{Brief: "you are builder"}, `"additionalContext":"you are builder"`),
			spec.CapGuardDynamic: reply(eventPreToolUse, spec.Reply{Deny: "no push"}, `"permissionDecision":"deny"`, `"permissionDecisionReason":"no push"`),
			spec.CapGuardClosed: func() error {
				if code := EncodeDeny(spec.Reply{Deny: "no push"}, failingWriter{}, &bytes.Buffer{}); code != DenyExit {
					return fmt.Errorf("a deny that cannot be written exits %d, want %d", code, DenyExit)
				}
				return nil
			},
			spec.CapAskBlock: func() error {
				e, err := ParseEvent([]byte(`{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{}}`))
				if err != nil || e.Tool != "AskUserQuestion" {
					return fmt.Errorf("the question's call reads as %q (%w)", e.Tool, err)
				}
				return reply(e.Kind, spec.Reply{Deny: "nobody answers"}, `"permissionDecision":"deny"`)()
			},
			spec.CapWakeIdle:  reply(eventSessionStart, spec.Reply{Watch: []string{"/state/inbox"}}, `"watchPaths":["/state/inbox"]`),
			spec.CapStopBlock: reply(eventStop, spec.Reply{StopBlock: "stand down first"}, `"decision":"block"`, `"reason":"stand down first"`),
			spec.CapProcess: func() error {
				if id, _ := c.Claim([]string{"claude", "--resume", sid}); id != sid {
					return fmt.Errorf("a command line names session %q, want %q", id, sid)
				}
				return nil
			},
			spec.CapOutputRewrite: reply(eventPostToolUse, spec.Reply{ToolOutput: &spec.ToolOutput{Tool: "Bash", Text: "short"}}, `"updatedToolOutput":{"stdout":"short"`),
			spec.CapMessaging: func() error {
				b, err := SettingsFile(SettingsSpec{Inbound: "accept"})
				if err != nil {
					return err
				}
				return has("settings", string(b), `"crossSessionInbound": "accept"`)
			},
			spec.CapContextControl: func() error {
				cmd, err := start(spec.StartSpec{Context: 400_000})
				if err != nil || !slices.Contains(cmd.Argv, "--autocompact") || !slices.Contains(cmd.Argv, "400000") {
					return fmt.Errorf("the start line %q does not compact at the roster's context (%w)", cmd.Argv, err)
				}
				return nil
			},
			spec.CapStrictMCP: func() error {
				cmd, err := start(spec.StartSpec{MCPConfig: "/s/mcp.json"})
				if err != nil || !slices.Contains(cmd.Argv, "--strict-mcp-config") {
					return fmt.Errorf("the start line %q is not strict (%w)", cmd.Argv, err)
				}
				b, err := SettingsFile(SettingsSpec{StrictMCP: true})
				if err != nil {
					return err
				}
				return has("settings", string(b), `"disableClaudeAiConnectors": true`)
			},
			spec.CapAttach: func() error {
				cmd, ok := Attach{}.Open(spec.Target{ShortID: "ab12cd34"})
				if !ok || !slices.Equal(cmd.Argv, []string{"claude", "attach", "ab12cd34"}) {
					return fmt.Errorf("the opener gives %q (%v)", cmd.Argv, ok)
				}
				return nil
			},
		},
	}
}

// Claude's fixtures produce each capability it declares, or refuse each it
// declares off with its reason, through the adapter's own code; the two no
// fixture here can produce are named in notCovered and nothing else is
// missing.
//
// What it costs when this fails: a capability is declared that nothing
// checks, so plan and doctor plan around a promise this adapter does not
// keep.
func TestClaudeKeepsItsDeclaredCaps(t *testing.T) {
	t.Parallel()
	faults := capsCase().Faults()
	var unexpected []string
	missing := map[spec.Capability]bool{}
	for _, f := range faults {
		found := false
		for c := range notCovered() {
			if strings.Contains(f, string(c)+" is declared") && strings.Contains(f, "no fixture") {
				missing[c], found = true, true
			}
		}
		if !found {
			unexpected = append(unexpected, f)
		}
	}
	for _, f := range unexpected {
		t.Error(f)
	}
	for c, why := range notCovered() {
		if !missing[c] {
			t.Errorf("%s is listed as not covered (%s) and has a fixture or another fault: take it off the list", c, why)
		}
	}
}
