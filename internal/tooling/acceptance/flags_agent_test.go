package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// agentRoster is a tree of five: hub is a top agent, lead and other report to
// it, builder to lead. A leaf is builder, and lead has one report.
const agentRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 5

[agents]
hub     = { kind = "builder", repo = "me/tidy" }
lead    = { kind = "builder", reports_to = "hub", repo = "me/tidy" }
builder = { kind = "builder", reports_to = "lead", repo = "me/tidy" }
other   = { kind = "builder", reports_to = "hub", repo = "me/tidy" }
deep    = { kind = "builder", reports_to = "builder", repo = "me/tidy" }
`

// asAgent is a run of args as the agent who (SKEIN_AGENT, in tidy), or as a
// person when who is "", on the fake tmux. It returns the binary's answer.
func asAgent(t *testing.T, who string, args ...string) clitest.Result {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(agentRoster), 0o644); err != nil {
		t.Fatal(err)
	}
	if who != "" {
		env["SKEIN_AGENT"], env["SKEIN_PROJECT"] = who, "tidy"
	}
	return run(args...)
}

// An agent acts on itself and the agents under it; a top agent and a person
// act on anyone. A leaf is refused on another agent, ending refused,
// naming who may, and so is a lead on an agent that is not under it. What
// passes the refusal goes on to the next check: start's dry run reaches the
// clone, which the made-up machine has no access to, and says the start would
// be refused for that, and stop finds nothing running.
//
// What it costs when this fails: a builder stops its lead's other agents, or
// a lead can no longer manage its own.
func TestAnAgentActsOnlyOnItselfAndTheAgentsUnderIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, who string
		args      []string
		code      int
		words     string
	}{
		{"a leaf is refused a start of another", "builder", []string{"agent", "start", "other", "--dry-run"}, ending.Code(ending.Refused), "builder may start only itself and the agents under it, and other is not one: hub (a top agent, no reports_to) or a person may start it"},
		{"a leaf is refused a stop of another", "builder", []string{"agent", "stop", "other", "--dry-run"}, ending.Code(ending.Refused), "builder may stop only itself and the agents under it"},
		{"a leaf is refused a park of another", "builder", []string{"agent", "pause", "other", "--dry-run"}, ending.Code(ending.Refused), "builder may pause only itself and the agents under it"},
		{"a lead is refused an agent not under it", "lead", []string{"agent", "start", "other", "--dry-run"}, ending.Code(ending.Refused), "lead may start only itself and the agents under it"},
		{"a lead stops its report", "lead", []string{"agent", "stop", "builder", "--dry-run"}, 0, "builder is not running"},
		{"a lead starts its report", "lead", []string{"agent", "start", "builder", "--dry-run"}, 0, "dry run, nothing started: builder would be refused: git: me/tidy"},
		{"a lead starts an agent two levels under it", "lead", []string{"agent", "start", "deep", "--dry-run"}, 0, "dry run, nothing started: deep would be refused: git: me/tidy"},
		{"a leaf starts itself", "builder", []string{"agent", "start", "builder", "--dry-run"}, 0, "dry run, nothing started: builder would be refused: git: me/tidy"},
		{"a top agent starts anyone", "hub", []string{"agent", "start", "builder", "--dry-run"}, 0, "dry run, nothing started: builder would be refused: git: me/tidy"},
		{"a person starts anyone", "", []string{"agent", "start", "other", "--dry-run"}, 0, "dry run, nothing started: other would be refused: git: me/tidy"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if r := asAgent(t, c.who, c.args...); r.Code != c.code || !strings.Contains(r.Out(), c.words) {
				t.Errorf("%s %v: exit %d, want %d with %q:\n%s", c.who, c.args, r.Code, c.code, c.words, r.Out())
			}
		})
	}
}

// --past-limit and --account are a person's to give: an agent giving either,
// on start, run or up, ends refused naming the flag and the agent.
//
// What it costs when this fails: an agent lifts the account limit a person set.
func TestAnAgentMayNotGivePastLimitOrAccount(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"agent", "start", "builder", "--past-limit", "--dry-run"}, {"agent", "start", "builder", "--account", "x", "--dry-run"},
		{"agent", "run", "builder", "--past-limit", "--dry-run"}, {"agent", "run", "builder", "--account", "x", "--dry-run"},
		{"fleet", "start", "--past-limit", "--dry-run"}, {"fleet", "start", "--account", "x", "--dry-run"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			if r := asAgent(t, "builder", args...); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "is a person's to give, and builder is an agent") {
				t.Errorf("%v: exit %d, want refused naming the agent:\n%s", args, r.Code, r.Out())
			}
		})
	}
}

// runBefore runs args in a made-up machine with the roster, and fails the test
// when the binary has not answered within a minute: a command that waits for
// a yes on a pipe never does.
func runBefore(t *testing.T, args ...string) clitest.Result {
	t.Helper()
	done := make(chan clitest.Result, 1)
	go func() { done <- asAgent(t, "", args...) }()
	select {
	case r := <-done:
		return r
	case <-time.After(time.Minute):
		t.Fatalf("%v waited for an answer with no terminal", args)
		return clitest.Result{}
	}
}

// With no terminal a dry run asks nothing: it prints no "Apply?", does not
// wait, ends on what it left undone and exits at once; with --json, a form
// a program reads, it prints no such line.
//
// What it costs when this fails: a script piping a command hangs on a question
// nobody reads, or a program's JSON ends on a line of prose.
func TestWithNoTerminalADryRunEndsOnWhatItLeftUndone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ args []string }{
		{[]string{"agent", "add", "e2e", "--kind", "e2e", "--dry-run"}}, {[]string{"agent", "remove", "other", "--dry-run"}}, {[]string{"agent", "rename", "other", "other2", "--dry-run"}},
		{[]string{"fleet", "init", "--dry-run"}}, {[]string{"fleet", "start", "--dry-run"}},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			t.Parallel()
			r := runBefore(t, c.args...)
			last := lastLine(r.Stdout)
			if strings.Contains(r.Out(), "Apply?") || !strings.Contains(last, "dry run, nothing ") {
				t.Errorf("%v: exit %d, want no Apply? and the last line what it left undone, got %q:\n%s", c.args, r.Code, last, r.Out())
			}
		})
	}
	for _, args := range [][]string{{"fleet", "start", "--json", "--dry-run"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			if r := runBefore(t, args...); strings.Contains(r.Out(), "Apply?") || strings.Contains(r.Stdout, "dry run, nothing ") {
				t.Errorf("%v: exit %d, want JSON with no dry run line and no Apply?:\n%s", args, r.Code, r.Out())
			}
		})
	}
}

// lastLine is the last line of out that holds something.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
