package acceptance

import (
	"runtime"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// upFlagRows are up's refusals, each through the binary with its exit code and
// words (7.7 rule 12, R1). None needs a roster: up refuses these before it
// opens one, so a row that starts to read the roster first reds on exit code.
var upFlagRows = []flagRow{
	{name: "up --watch alone needs --apply", args: []string{"up", "--watch"}, flags: []string{"--watch"},
		code: ending.Code(ending.Usage), stderr: []string{"--watch applies each round, so it needs --apply"}},
	{name: "up --past-limit --watch needs --foreground", args: []string{"up", "--past-limit", "--watch"}, flags: []string{"--past-limit", "--watch"},
		code: ending.Code(ending.Usage), stderr: watchNeeds("--past-limit")},
	{name: "up --account --watch needs --foreground", args: []string{"up", "--account", "work", "--watch"}, flags: []string{"--account", "--watch"},
		code: ending.Code(ending.Usage), stderr: watchNeeds("--account")},
	{name: "up --log goes with --watch", args: []string{"up", "--log", "/tmp/watch.log"}, flags: []string{"--log"},
		code: ending.Code(ending.Usage), stderr: []string{"--log is the watch's log: it goes with --watch"}},
	{name: "up --log --watch needs --foreground", args: []string{"up", "--log", "/tmp/watch.log", "--watch"}, flags: []string{"--log", "--watch"},
		code: ending.Code(ending.Usage), stderr: watchNeeds("--log")},
	{name: "up --watch-binary takes only this", args: []string{"up", "--watch-binary=x"}, flags: []string{"--watch-binary"},
		code: ending.Code(ending.Usage), stderr: []string{"--watch-binary=x: the one value is this"}},
	{name: "up --json is a dry run's form", args: []string{"up", "--json", "--apply"}, flags: []string{"--json", "--apply"},
		code: ending.Code(ending.Usage), stderr: []string{"--json is the plan's form"}},
	{name: "up --past-limit is a person's, not an agent's", args: []string{"up", "--past-limit"}, flags: []string{"--past-limit"},
		env: map[string]string{"SKEIN_AGENT": "builder-2"}, code: ending.Code(ending.Refused), stdout: []string{"--past-limit is a person's to give, and builder-2 is an agent"}},
}

// watchNeeds is the words of the refusal for a flag the login service's
// watch cannot carry. Where launchd (macOS) or systemd (Linux) runs the
// watch it is --foreground, naming that host; where neither does, the flag
// passes and the dry run refuses for want of --apply. Each OS pins the
// refusal it really gives, so each stays held.
func watchNeeds(flag string) []string {
	switch runtime.GOOS { //nolint:forbidigo // each system's login service gives its own words
	case "darwin":
		return []string{flag + " with --watch needs --foreground: launchd's watch takes no flags"}
	case "linux":
		return []string{flag + " with --watch needs --foreground: systemd's watch takes no flags"}
	}
	return []string{"--watch applies each round, so it needs --apply"}
}

// Each of up's refusals holds through the binary, in parallel (ruling 83).
//
// What it costs when this fails: up --watch --past-limit installs a login
// service's watch that silently drops the flag, or an agent lifts a limit a person set.
func TestUpsFlagsAreRefusedAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, upFlagRows)
}

// A dry run with --json prints the plan as JSON, the start of the hub the
// roster declares and the builder it leaves, and writes nothing (R1). It exits
// 0, as up's dry run does; plan is the command that ends failed for a plan with
// work in it. The words differ between the two forms, and the code does not.
//
// What it costs when this fails: a script reading up --json gets prose, or a
// dry run starts the hub it only planned.
func TestADryUpAsJSONPrintsThePlan(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	r := run("up", "--json")
	if r.Code != 0 || !strings.Contains(r.Stdout, `"do": "start"`) || !strings.Contains(r.Stdout, `"agent": "hub"`) || strings.Contains(r.Stdout, "dry run, nothing started") {
		t.Errorf("up --json: exit %d, want 0 with the plan as JSON:\n%s", r.Code, r.Out())
	}
	if p := run("up"); p.Code != 0 || !strings.Contains(p.Out(), "dry run, nothing started") {
		t.Errorf("up: exit %d, want 0 and the dry run's words:\n%s", p.Code, p.Out())
	}
	if n := strings.Count(calls(t, env), "new-session"); n != 1 {
		t.Errorf("%d sessions started by a dry run, and the builder's was the only one:\n%s", n, calls(t, env))
	}
}

// B-106: with claude's session list unreadable, up ends failed with --json and
// without it, and nothing starts: the fake tmux sees no session beyond the
// builder's, and no hub exists.
//
// What it costs when this fails: a blind plan reads as a clean one to the
// script behind --json, which goes on to start beside a running agent.
func TestABlindUpExitsSixtyNineWithAndWithoutJSON(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	env["SKEIN_CLAUDE"] = "/nonexistent/claude"
	for _, args := range [][]string{{"up"}, {"up", "--json"}, {"up", "--apply"}} {
		if r := run(args...); r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "claude's session list is unread") {
			t.Errorf("%v: exit %d, want failed naming the list:\n%s", args, r.Code, r.Out())
		}
	}
	if n := strings.Count(calls(t, env), "new-session"); n != 1 {
		t.Errorf("%d sessions started, and the builder's was the only one:\n%s", n, calls(t, env))
	}
}
