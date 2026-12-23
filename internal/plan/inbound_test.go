package plan

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

func member(name, parent, mode, inbound string) Agent {
	return Agent{Name: name, Parent: parent, Effective: roster.Effective{Mode: mode, Inbound: inbound}}
}

// A child in acceptEdits under a hub adopted in bypassPermissions
// has every message from it held, and plan says so with the fix; accept on
// the child, a parent in the same class, an explicit hold, and an agent
// with no parent say nothing. A parent whose mode was not read is said to
// be unread, never taken as the roster's. Only bypassPermissions is the
// bypass class; plan may be either.
//
// What it costs when this fails: the hub tasks its team and nothing
// arrives, each message waiting on a dialog nobody is at.
func TestAChildInAnotherClassThanItsParentIsWarnedItsMessagesAreHeld(t *testing.T) {
	agents := []Agent{
		member("hub", "", "acceptEdits", ""),
		member("builder-1", "hub", "acceptEdits", ""),
		member("builder-2", "hub", "acceptEdits", "accept"),
		member("e2e", "hub", "acceptEdits", "hold"),
		member("solo", "", "", ""),
	}
	adopted := map[string]Observed{"hub": {Adopted: true}}
	got := Inbound(agents, adopted, map[string]LiveMode{"hub": {Mode: "bypassPermissions"}})
	if len(got) != 1 || !strings.HasPrefix(got[0], "builder-1: messages from hub will be held until a person approves (Claude holds messages across permission-mode classes: hub runs in bypassPermissions, builder-1 in acceptEdits); set cross_session_inbound = \"accept\" on builder-1, or run both in one class, "+InboundDocs) {
		t.Errorf("bypass hub: %q", got)
	}
	if got := Inbound(agents, adopted, map[string]LiveMode{"hub": {Mode: "auto"}}); len(got) != 0 {
		t.Errorf("a hub in auto is the team's class: %q", got)
	}
	// Not adopted: the hub runs as skein starts it, in its configured mode.
	if got := Inbound(agents, map[string]Observed{}, map[string]LiveMode{"hub": {Mode: "bypassPermissions"}}); len(got) != 0 {
		t.Errorf("a hub skein starts is its roster's mode: %q", got)
	}
	got = Inbound(agents, adopted, map[string]LiveMode{"hub": {Unread: "no transcript of session x"}})
	if len(got) != 1 || !strings.Contains(got[0], "builder-1: hub's mode unread (no transcript of session x)") || !strings.Contains(got[0], InboundDocs) {
		t.Errorf("unread hub: %q", got)
	}
	if got := Inbound(agents, adopted, nil); len(got) != 1 || !strings.Contains(got[0], "hub's mode unread (not read)") {
		t.Errorf("hub never read: %q", got)
	}
	if got := Inbound(agents, adopted, map[string]LiveMode{"hub": {Mode: "plan"}}); len(got) != 1 || !strings.Contains(got[0], "may be held") {
		t.Errorf("plan-mode hub: %q", got)
	}
	// A child in default mode (unset) prompts, as acceptEdits does.
	if got := Inbound([]Agent{member("hub", "", "", ""), member("b", "hub", "", "")}, adopted, map[string]LiveMode{"hub": {Mode: "bypassPermissions"}}); len(got) != 1 || !strings.Contains(got[0], "b in default") {
		t.Errorf("default child: %q", got)
	}
	// the classes themselves: only bypassPermissions skips the prompts, and plan may go either way
	for mode, want := range map[string]string{"bypassPermissions": ClassBypass, "acceptEdits": ClassPrompting, "default": ClassPrompting,
		"": ClassPrompting, "auto": ClassPrompting, "dontAsk": ClassPrompting, "plan": classEither} {
		if got := Class(mode); got != want {
			t.Errorf("%q is %s, want %s", mode, got, want)
		}
	}
}

// plan and doctor say plainly which agents run in bypassPermissions,
// what the mode drops and what of skein's still holds; nothing is said of
// an agent in a prompting mode or plan mode.
//
// What it costs when this fails: a person reads a plan that starts agents
// with no prompts and nothing in it says so.
func TestAnAgentInBypassIsSaidToRunInIt(t *testing.T) {
	got := Bypassing([]Agent{member("hub", "", "acceptEdits", ""), member("builder-1", "hub", "bypassPermissions", "accept"),
		member("e2e", "hub", "plan", ""), member("solo", "", "", "")})
	if len(got) != 1 || !strings.HasPrefix(got[0], "builder-1 runs in bypassPermissions: no permission prompts, and its allow rules have no effect; its deny rules and skein's guards (the phase gate, the ask guard, the heavy-job slot) still hold, "+SkipChecksDocs) {
		t.Errorf("%q", got)
	}
}

// A roster whose operator channel says it has none is warned once,
// in the channel's own words; with none to say, no agents, or a project
// that tells no person, nothing is said.
//
// What it costs when this fails: every notice to the operator, a dialog
// blocked for a quarter of an hour among them, goes nowhere and only an
// event nobody reads says so.
func TestARosterWithNoOperatorChannelIsWarnedOnce(t *testing.T) {
	agents := []Agent{member("hub", "", "", ""), member("b", "hub", "", "")}
	got := NoChannel(agents, "no channel is set", false)
	if len(got) != 1 || got[0] != "no channel is set" {
		t.Errorf("no channel: %q", got)
	}
	if got := NoChannel(agents, "", false); len(got) != 0 {
		t.Errorf("a channel set: %q", got)
	}
	if got := NoChannel(nil, "no channel is set", false); len(got) != 0 {
		t.Errorf("no agents: %q", got)
	}
	if got := NoChannel(agents, "no channel is set", true); len(got) != 0 {
		t.Errorf("operator = \"none\": %q", got)
	}
}

// A roster with agents is warned once where machine.toml sets ntfy and the
// roster has no route; with a route, with no ntfy or with no agents,
// nothing is said.
//
// What it costs when this fails: a person who set a channel waits for
// notices that no route sends, and nothing says why.
func TestAChannelWithNoRouteIsWarnedOnce(t *testing.T) {
	t.Parallel()
	agents := []Agent{member("hub", "", "", ""), member("b", "hub", "", "")}
	const ntfy = "https://box.example.com/skein"
	if got := NoRoute(agents, ntfy, false); len(got) != 1 || !strings.Contains(got[0], "nothing is sent") {
		t.Errorf("no route: %q", got)
	}
	for _, c := range []struct {
		name   string
		agents []Agent
		ntfy   string
		routed bool
	}{{"a route", agents, ntfy, true}, {"no ntfy", agents, "", false}, {"no agents", nil, ntfy, false}} {
		if got := NoRoute(c.agents, c.ntfy, c.routed); len(got) != 0 {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}
