package spec_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// theSeventeen are the sixteen capabilities and process, then output-rewrite
// (G-529), written out here so a name dropped from spec.Capabilities is
// caught by name. The name stays for the count the ruling made.
var theSeventeen = []spec.Capability{
	"status", "session-id", "resume", "brief", "brief-after-compact", "guard-dynamic",
	"guard-closed", "ask-block", "wake-idle", "stop-block", "waiting", "messaging",
	"context-control", "strict-mcp", "account", "attach", "process", "output-rewrite",
}

// full declares each of the seventeen: on, but a reasoned partial and off
// among them.
func full() spec.Caps {
	c := spec.Caps{}
	for _, name := range theSeventeen {
		c[name] = spec.CapEntry{State: spec.CapOn}
	}
	c["status"] = spec.CapEntry{State: spec.CapOn, Rung: spec.RungHooks}
	c["attach"] = spec.CapEntry{State: spec.CapPartial, Reason: "attach only, no remote"}
	c["strict-mcp"] = spec.CapEntry{State: spec.CapOff, Reason: "no MCP allow list"}
	return c
}

// A runtime's Caps names all seventeen capabilities, each on, partial or
// off, and a partial or off one says why; Validate refuses one left out, a
// reasonless partial or off, an unknown state and a name that is not a
// capability, naming each.
//
// What it costs when this fails: a second runtime leaves a capability
// unsaid and plan and doctor treat it as held, or say it is missing without
// a reason a person can act on.
func TestCapsComplete(t *testing.T) {
	if err := full().Validate(); err != nil {
		t.Fatalf("all seventeen declared: %v", err)
	}
	for _, name := range theSeventeen {
		c := full()
		delete(c, name)
		wantRefused(t, "left out", c, string(name)+": not declared")
	}
	for _, st := range []spec.CapState{spec.CapPartial, spec.CapOff} {
		c := full()
		c["resume"] = spec.CapEntry{State: st, Reason: "  "}
		wantRefused(t, string(st)+" with no reason", c, "resume: "+string(st)+" with no reason")
	}
	c := full()
	c["waiting"] = spec.CapEntry{State: "maybe", Reason: "unsure"}
	wantRefused(t, "an unknown state", c, `waiting: state "maybe" is not on, partial or off`)
	c = full()
	c["telepathy"] = spec.CapEntry{State: spec.CapOn}
	wantRefused(t, "an unknown name", c, "telepathy: not a capability")
	if err := (spec.Caps{}).Validate(); err == nil || strings.Count(err.Error(), "not declared") != len(theSeventeen) {
		t.Errorf("an empty Caps: %v, want each of the %d named", err, len(theSeventeen))
	}
}

func wantRefused(t *testing.T, what string, c spec.Caps, want string) {
	t.Helper()
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: Validate gave %v, want it to name %q", what, err, want)
	}
}

// The status capability alone names a rung: one of the ladder's, none for a
// status that is off and only then, and no other capability carries one.
// Validate refuses a status with no rung or a name that is no rung, a rung
// on any other capability, none on a status that is on and a rung on one
// that is off.
//
// What it costs when this fails: a runtime's rung goes unsaid or is claimed
// by a capability that has none, and the ladder's claim is read from a table
// that does not hold (R5).
func TestStatusRungIsDeclaredOnStatusAlone(t *testing.T) {
	t.Parallel()
	for _, r := range []spec.StatusRung{spec.RungHooks, spec.RungStream, spec.RungProcess} {
		c := full()
		c["status"] = spec.CapEntry{State: spec.CapOn, Rung: r}
		if err := c.Validate(); err != nil {
			t.Errorf("status on at %s: %v", r, err)
		}
	}
	c := full()
	c["status"] = spec.CapEntry{State: spec.CapOff, Reason: "reads none", Rung: spec.RungNone}
	if err := c.Validate(); err != nil {
		t.Errorf("status off with none: %v", err)
	}
	c = full()
	c["status"] = spec.CapEntry{State: spec.CapOn}
	wantRefused(t, "status with no rung", c, `status: rung "" is not hooks, stream, process or none`)
	c["status"] = spec.CapEntry{State: spec.CapOn, Rung: "telepathy"}
	wantRefused(t, "status with an unknown rung", c, `rung "telepathy" is not`)
	c["status"] = spec.CapEntry{State: spec.CapOn, Rung: spec.RungNone}
	wantRefused(t, "status on with none", c, `on with rung "none"`)
	c["status"] = spec.CapEntry{State: spec.CapOff, Reason: "reads none", Rung: spec.RungHooks}
	wantRefused(t, "status off with a rung", c, `off with rung "hooks"`)
	c = full()
	c["resume"] = spec.CapEntry{State: spec.CapOn, Rung: spec.RungHooks}
	wantRefused(t, "a rung on resume", c, `resume: a rung "hooks", which only status declares`)
}
