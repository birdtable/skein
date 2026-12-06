package guard

import (
	"errors"
	"strings"
	"testing"
)

// push is a git push the roster's [gate] holds, from builder-2, whose
// roster repo is acme/shop, in the paused phase.
func push(line string) GateInput {
	paused := HookPhase{Configured: true, Name: "paused", Decision: "AC-12", Repos: []string{"acme/hq"}}
	return GateInput{Tool: BashTool, Command: line, Rule: "git push *", Words: []string{"git", "push"}, Phase: paused, Agent: "acme/shop", AllowPaths: []string{"docs/**", "*.md"}}
}

// The gate holds a push to a repo the phase leaves out and lets one to its
// repos through, lets a push carrying only allow_paths through and names
// the first path outside them, tells a line that commits and pushes at once
// how to go through, holds a deploy, and holds whatever it could not
// read; a line the roster's [gate] does not hold, a comment that only
// mentions a push among them, is no business of it (its parsing is domain/gate's),
// and an unread anything fails closed.
//
// What it costs when this fails: a paused phase's code push lands, or a
// ticket comment about a push stops a builder for the night.
func TestTheGateHoldsAPushAndNotAComment(t *testing.T) {
	unread := errors.New("git fetch: could not read from remote repository")
	for _, c := range []struct {
		name       string
		in         func(GateInput) GateInput
		deny, held bool
		says       string
	}{
		{"a push to a repo the phase leaves out", func(g GateInput) GateInput { g.AllowPaths = nil; return g }, true, true,
			"skein gate: the phase is paused (AC-12), and it lets Bash(git push *) reach only acme/hq. This command, to acme/shop, is held until the phase changes"},
		{"a comment that mentions a push", func(g GateInput) GateInput { g.Rule, g.Words = "", nil; return g }, false, false, ""},
		{"a docs-only push", func(g GateInput) GateInput { g.Carries = []string{"docs/runs/2026-10-21.md", "README.md"}; return g }, false, true,
			"phase paused holds acme/shop, and this push carries only docs/**, *.md"},
		{"a push carrying code", func(g GateInput) GateInput { g.Carries = []string{"docs/a.md", "main.go"}; return g }, true, true, "carries main.go, outside docs/**, *.md"},
		{"commit and push in one line", func(g GateInput) GateInput { g.Command = `git commit -qam "docs" && git push`; return g }, true, true,
			"Commit first, then run git push in a command of its own"},
		{"a push whose paths are unread", func(g GateInput) GateInput { g.CarriesErr = errors.New("git diff: no upstream"); return g }, true, true,
			"could not read what this push carries"},
		{"a deploy", func(g GateInput) GateInput {
			g.Rule, g.Words = "make deploy *", []string{"make", "deploy", "prod"}
			return g
		}, true, true,
			"Bash(make deploy *) reach only acme/hq"},
		{"a push while building", func(g GateInput) GateInput {
			g.Phase = HookPhase{Configured: true, Name: "building", Decision: "AC-11", Repos: []string{"*"}}
			return g
		}, false, true, "phase building lets Bash(git push *) reach acme/shop"},
		{"no [phase]", func(g GateInput) GateInput { g.Phase = HookPhase{}; return g }, false, true, "no [phase]: always building"},
		{"an unread phase", func(g GateInput) GateInput { g.Phase = HookPhase{Configured: true, Err: unread}; return g }, true, true,
			"the phase could not be read, so Bash(git push *) is held"},
		{"an unread roster", func(g GateInput) GateInput { g.Roster = errors.New("skein.toml:3: bad"); return g }, true, true, "the roster could not be read"},
		{"an unread roster and no push", func(g GateInput) GateInput { g.Roster, g.Rule = errors.New("skein.toml:3: bad"), ""; return g }, false, false, ""},
		{"an unread payload", func(g GateInput) GateInput { g.Payload = errors.New("unexpected end of JSON input"); return g }, true, false,
			"the hook's payload could not be read"},
		{"a tool that is not Bash", func(g GateInput) GateInput { g.Tool = AskTool; return g }, false, false, ""},
		{"a push through Monitor", func(g GateInput) GateInput { g.Tool, g.AllowPaths = MonitorTool, nil; return g }, true, true,
			"it lets Monitor(git push *) reach only acme/hq"},
		{"a Monitor line the gate does not hold", func(g GateInput) GateInput { g.Tool, g.Rule, g.Words = MonitorTool, "", nil; return g }, false, false, ""},
		{"a PowerShell line", func(g GateInput) GateInput { g.Tool, g.Rule, g.Words = PowerShellTool, "", nil; return g }, true, false,
			"skein cannot read a PowerShell line, so it is refused"},
		{"a PowerShell line, the phase building", func(g GateInput) GateInput {
			g.Tool, g.Phase = PowerShellTool, HookPhase{Configured: true, Name: "building", Repos: []string{"*"}}
			return g
		}, true, false, "run the command through Bash"},
	} {
		v := Gate(c.in(push("git push")))
		if v.Deny != c.deny || v.Held != c.held || !strings.Contains(v.Reason, c.says) {
			t.Errorf("%s: %+v, want deny %v held %v saying %q", c.name, v, c.deny, c.held, c.says)
		}
	}
}

// The repo a held push reaches is the one its remote names, which
// outranks the agent's roster repo; with no remote read it is the roster's,
// and with neither the refusal says it could not read one.
//
// What it costs when this fails: a builder whose roster names one repo
// pushes to the phase's own repo from a clone of it and is held for the
// night, or a push to a held repo goes through under the roster's name.
func TestTheGateReadsTheRepoFromTheRemote(t *testing.T) {
	g := push("git push")
	g.AllowPaths = nil
	g.Remote = "acme/hq"
	if v := Gate(g); v.Deny || v.Reason != "phase paused lets Bash(git push *) reach acme/hq" {
		t.Errorf("a push whose origin is acme/hq: %+v", v)
	}
	g.Remote = ""
	if v := Gate(g); !v.Deny || !strings.Contains(v.Reason, "to acme/shop,") {
		t.Errorf("no remote read, and the roster's repo was not the one held: %+v", v)
	}
	g.Agent = ""
	if v := Gate(g); !v.Deny || !strings.Contains(v.Reason, "to a repo skein could not read,") {
		t.Errorf("neither repo read: %+v", v)
	}
}
