package hook

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

var errAny = errors.New("skein.toml:3: launcher \"nope\" is not one of tmux")

// denied is the deny reason x printed, "" when it printed none.
func denied(t *testing.T, x *fixture) string {
	t.Helper()
	if x.out.Len() == 0 {
		return ""
	}
	var o preToolUseOut
	if err := json.Unmarshal(x.out.Bytes(), &o); err != nil || o.HookSpecificOutput.HookEventName != "PreToolUse" || o.HookSpecificOutput.PermissionDecision != "deny" {
		t.Fatalf("not a deny: %v %s", err, x.out.String())
	}
	return o.HookSpecificOutput.PermissionDecisionReason
}

const ask = `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which repo?","header":"Repo","options":[{"label":"shop"}]}]}}`

// The hook hands the ask guard the roster's kind and a freshly fetched
// phase, prints guard.Ask's refusal as the runtime's deny and records it,
// records the question of an agent the ask list names, the hub, which goes
// on,
// hands it the unread roster and payload it could not read, and guards no
// session skein did not start (R2). The decision's own rows are
// domain/guard's TestTheAskGuardDeniesInAnUnattendedPhaseAndFailsClosed.
//
// Kept for B-496 (a guard that read no fresh phase denied everything) and
// G-073 (the ask guard's unattended reason).
//
// What it costs when this fails: the guard decides right and the hook asks it
// about a stale phase, or prints nothing, and the builder's question reaches
// the operator at 02:00.
func TestTheHookAsksTheAskGuardWithAFreshPhase(t *testing.T) {
	x := newFixture(t, "builder-2", "night")
	if code := x.run("PreToolUse", GuardAsk, ask); code != 0 {
		t.Fatalf("exit %d", code)
	}
	golden(t, "deny-ask-builder-2-night.json", x.out.String())
	if k := x.kinds(); len(k) != 2 || k[0] != "tool.before" || k[1] != "guard.decision" || x.events[1].Str("decision") != "deny" {
		t.Errorf("%v", k)
	}
	hub := newFixture(t, "hub", "night")
	if hub.run("PreToolUse", GuardAsk, ask); !strings.HasPrefix(denied(t, hub), brief.Recorded) {
		t.Error("ask = [hub] and the hub's question was not recorded")
	}
	golden(t, "deny-ask-hub-night.json", hub.out.String())
	if k := hub.kinds(); len(k) != 2 || k[0] != "tool.before" || k[1] != "guard.decision" || hub.events[1].Str("decision") != "record" || hub.events[1].Str("question") != "Which repo?" {
		t.Errorf("the hub's recorded question: %v %+v", k, hub.events)
	}
	y := newFixture(t, "builder-2", "building")
	if y.run("PreToolUse", GuardAsk, ask); denied(t, y) != "" || y.phase.Fetched != 1 {
		t.Errorf("building denied a question, or read no fresh phase (%d fetches)", y.phase.Fetched)
	}
	for name, x := range map[string]*fixture{"unread phase": newFixture(t, "builder-2", "unread"), "unread roster": newFixture(t, "builder-2", "night"), "bad payload": newFixture(t, "builder-2", "night")} {
		payload := ask
		switch name {
		case "unread roster":
			x.loadErr = errAny
		case "bad payload":
			payload = "{not json"
		}
		if x.run("PreToolUse", GuardAsk, payload); !strings.HasPrefix(denied(t, x), brief.Unattended) {
			t.Errorf("%s let the question through", name)
		}
	}
	y = newFixture(t, "builder-2", "unread")
	golden(t, "deny-ask-builder-2-unread.json", func() string { y.run("PreToolUse", GuardAsk, ask); return y.out.String() }())
	none := newFixture(t, "builder-2", "night")
	none.d.Env = Env{}
	if none.run("PreToolUse", GuardAsk, ask); none.out.Len() != 0 || len(none.events) != 0 {
		t.Error("a session skein did not start was guarded (R2)")
	}
	if code := none.run("PreToolUse", "nope", ask); code != 0 {
		t.Error("an unknown guard outside skein's sessions")
	}
	x = newFixture(t, "builder-2", "building")
	if x.run("PreToolUse", "nope", ask); !strings.Contains(denied(t, x), `no guard called "nope"`) {
		t.Error("an unknown guard name let the tool through")
	}
}

// The hook matches a line against the roster's [gate] and reads the phase
// only for one it holds, so a comment that mentions a push reads nothing
// (a line is read as a shell reads it); it hands guard.Gate the push's remote, which outranks the roster's
// repo, and reads what the push carries only when the phase holds the repo;
// it prints the gate's refusal as the runtime's deny and records the
// decision, and an unread roster or payload holds a push (R9). The
// decision's own rows are domain/guard's TestTheGateHoldsAPushAndNotAComment
// and TestTheGateReadsTheRepoFromTheRemote.
//
// What it costs when this fails: the gate decides right on values the hook
// never read, and a paused phase's code push lands, or every comment about a
// push fetches the phase.
func TestTheHookFeedsTheGateWhatTheLineNeeds(t *testing.T) {
	x := newFixture(t, "builder-2", "paused")
	x.d.Remote = func(_ ctxT, dir string) (string, error) { return "acme/" + filepath.Base(dir), nil }
	x.run("PreToolUse", GuardGate, bashIn(isolate.TempDir(t), "cd ../shop && git push -u origin HEAD"))
	if r := denied(t, x); !strings.Contains(r, "the phase is paused (acme-12)") || !strings.Contains(r, "to acme/shop") {
		t.Errorf("%q", r)
	}
	golden(t, "deny-gate-builder-2-paused.json", x.out.String())

	for _, c := range []string{
		`gh issue comment 41 --body "gated at 3f2a9c1; git push after review"`,
		"ls # git push later",
		"git status",
	} {
		y := newFixture(t, "builder-2", "paused")
		if y.run("PreToolUse", GuardGate, bash(c)); denied(t, y) != "" || y.phase.Calls != 0 || !slices.Equal(y.kinds(), []string{"tool.before"}) {
			t.Errorf("%q: denied, or the phase was read (%d) for a command the gate does not hold", c, y.phase.Calls)
		}
	}
	hub := newFixture(t, "hub", "paused")
	hub.outErr = errors.New("what the push carries was read")
	if hub.run("PreToolUse", GuardGate, bash("git push origin main")); denied(t, hub) != "" || len(hub.events) != 2 || hub.events[1].Str("decision") != "allow" {
		t.Errorf("a push to the phase's own repo was held, or read what it carries: %q", denied(t, hub))
	}
	docs := newFixture(t, "builder-2", "paused")
	docs.outgoing = []string{"docs/runs/2026-10-21.md", "README.md"}
	if docs.run("PreToolUse", GuardGate, bash("git push")); denied(t, docs) != "" {
		t.Error("a docs-only push was held")
	}
	docs.outgoing = []string{"docs/a.md", "main.go"}
	if docs.run("PreToolUse", GuardGate, bash("git push")); !strings.Contains(denied(t, docs), "carries main.go, outside") {
		t.Errorf("what the push carries was not handed to the gate: %q", denied(t, docs))
	}
	roster := newFixture(t, "builder-2", "building")
	roster.loadErr = errAny
	if roster.run("PreToolUse", GuardGate, bash("git push")); !strings.Contains(denied(t, roster), "the roster could not be read") {
		t.Error("an unread roster let a push through")
	}
	if roster.run("PreToolUse", GuardGate, bash("npm test")); denied(t, roster) != "" {
		t.Error("an unread roster held a command that is no push")
	}
	if roster.run("PreToolUse", GuardGate, "{"); denied(t, roster) == "" {
		t.Error("an unreadable payload went through the gate")
	}
	// A Remote that reads the push's repo outranks the agent's roster repo:
	// builder-2's is acme/shop, which the paused phase leaves out.
	remote := newFixture(t, "builder-2", "paused")
	remote.d.Remote = func(_ ctxT, _ string) (string, error) { return "acme/hq", nil }
	if remote.run("PreToolUse", GuardGate, bash("git push")); denied(t, remote) != "" {
		t.Error("a push whose origin is acme/hq was held")
	}
}

// A pkill or killall line the agent's roster denies is answered by the hook
// first, with a denial that names skein job stop, which ends the caller's
// own runs by their slots; a line the roster does not deny, or a roster the
// hook can't read, gets no word from it (#413, #908).
//
// What it costs when this fails: an agent told only "denied" tries the next
// spelling of the same kill, or gives up on a run it could have stopped,
// and a pattern kill that gets through ends other agents' gates.
func TestAPatternKillIsDeniedWithTheJobStopAlternative(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "acme")
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(dir, "kinds", "builder.toml")
	b, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kind, append([]byte("deny = [\"Bash(pkill -f*)\", \"Bash(killall:*)\"]\n"), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func(string) (*Project, error) {
		tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: "testdata/machine.toml"})
		if err != nil {
			return nil, err
		}
		return &Project{Tree: tr}, nil
	}
	bash := func(cmd string) string {
		in, _ := json.Marshal(map[string]any{"session_id": "s1", "hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]string{"command": cmd}})
		return string(in)
	}
	for _, c := range []struct {
		agent, cmd, rule string // rule "" is no denial from the hook
	}{
		{"builder-2", `pkill -f "go test ./internal/cli/cmd"`, "Bash(pkill -f*)"},
		{"builder-2", "cd /tmp && killall node", "Bash(killall:*)"},
		{"builder-2", `PKILL -f "go test"`, "Bash(pkill -f*)"},
		{"builder-2", "Killall node", "Bash(killall:*)"},
		{"builder-2", "PKILL node", ""},              // as pkill node
		{"builder-2", "pkill node", ""},              // the roster denies pkill -f, not this
		{"builder-2", "echo pkill -f is denied", ""}, // no kill runs
		{"builder-2", "go test ./internal/jobs", ""}, // no kill named
		{"hub", `pkill -f "go test"`, ""},            // the lead's kind denies nothing
	} {
		x := newFixture(t, c.agent, "building")
		x.d.Load = load
		if code := x.run("PreToolUse", "", bash(c.cmd)); code != 0 {
			t.Fatalf("%s: exit %d", c.cmd, code)
		}
		why := denied(t, x)
		switch {
		case c.rule == "" && why != "":
			t.Errorf("%s %q: denied, %q", c.agent, c.cmd, why)
		case c.rule != "" && (!strings.Contains(why, "skein job stop ends your own heavy runs") || !strings.Contains(why, c.rule)):
			t.Errorf("%s %q: %q names no skein job stop for %s", c.agent, c.cmd, why, c.rule)
		case c.rule != "":
			if k := x.kinds(); len(k) != 2 || k[1] != "guard.decision" || x.events[1].Str("guard") != "kill" {
				t.Errorf("%q recorded %v", c.cmd, k)
			}
		}
	}
	// a roster it can't read says nothing: the roster's own rule still holds (R9)
	x := newFixture(t, "builder-2", "building")
	x.loadErr = errAny
	if x.run("PreToolUse", "", bash(`pkill -f "go test"`)); denied(t, x) != "" {
		t.Error("an unread roster denied")
	}
}

// A deny rule on a name 0.6 retires refuses today's name at the hook, saying
// the rule as the roster has it and its line, and so does a [rules] line.
//
// What it costs when this fails: a running agent, started with the old rules,
// stops the fleet under the new name, or is refused by a rule nobody can find.
func TestADenyOnARetiredCommandRefusesItsNewName(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the environment
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(dir, "kinds", "builder.toml")
	b, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kind, append([]byte("deny = [\"Bash(skein stop*)\", \"Bash(skein release*)\", \"Bash(skein *rename* *)\"]\n"), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ cmd, rule string }{
		{"skein agent stop web --apply", "Bash(skein stop*), so Bash(skein agent stop*) too (kinds/builder.toml:1 deny)"},
		{"cd /tmp && skein fleet stop", "Bash(skein stop*), so Bash(skein fleet stop*) too (kinds/builder.toml:1 deny)"},
		{"skein agent send web --held --apply", "Bash(skein release*), so Bash(skein agent send * --held*) too"},
		{"skein agent send web hi", ""},
		{"skein agent rename web api", "Bash(skein *rename* *), so Bash(skein agent rename *) too"},
		{"skein agent pause web", ""},
		{"skein agent start web", ""},
	} {
		x := newFixture(t, "builder-2", "building")
		x.d.Load = func(string) (*Project, error) {
			tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: "testdata/machine.toml"})
			if err != nil {
				return nil, err
			}
			return &Project{Tree: tr}, nil
		}
		in, _ := json.Marshal(map[string]any{"session_id": "s1", "hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]string{"command": c.cmd}})
		x.run("PreToolUse", "gate", string(in))
		if why := denied(t, x); (why == "") != (c.rule == "") || !strings.Contains(why, c.rule) {
			t.Errorf("%q: %q, want %q", c.cmd, why, c.rule)
		}
	}
}
