package spec

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// A CapState is how much of one capability a runtime holds: on, partial or
// off.
type CapState string

// The three states. A partial or off one carries a reason, so plan and
// doctor can say what the runtime cannot hold, and why.
const (
	CapOn      CapState = "on"
	CapPartial CapState = "partial"
	CapOff     CapState = "off"
)

// A StatusRung is the highest rung of the status ladder a
// runtime reaches: hooks, stream, process, or none where it reads no status.
// It is declared on the status capability's entry alone, and the contract
// suite refuses a claim above the highest rung a fixture produced. Unread
// is never a rung (R5).
type StatusRung string

// The rungs, highest first, then none.
const (
	RungHooks   StatusRung = "hooks"
	RungStream  StatusRung = "stream"
	RungProcess StatusRung = "process"
	RungNone    StatusRung = "none"
)

// StatusRungs are the declarable rungs, highest first, a new slice each call.
func StatusRungs() []StatusRung {
	return []StatusRung{RungHooks, RungStream, RungProcess, RungNone}
}

// Rank is the rung's place in StatusRungs, 0 for the highest, and -1 for a
// name that is no rung.
func (r StatusRung) Rank() int { return slices.Index(StatusRungs(), r) }

// A CapEntry is one capability as a runtime declares it: its state and,
// where it is not on, the reason. Rung is set on the status capability's
// entry and on no other: the highest rung of the ladder the runtime reaches.
type CapEntry struct {
	State  CapState
	Reason string
	Rung   StatusRung
}

// Caps is what a runtime declares of every capability: each one in
// Capabilities, never one left out, so a second runtime states what it
// lacks instead of leaving it unsaid (5 Runtime, ruling 58).
type Caps map[Capability]CapEntry

// Validate is nil when c names each capability once with a known state, a
// reason on every partial or off one, and nothing outside Capabilities. Its
// error names every miss, in Capabilities' order, then the unknown names.
func (c Caps) Validate() error {
	var miss []string
	for _, name := range Capabilities {
		e, ok := c[name]
		switch {
		case !ok:
			miss = append(miss, fmt.Sprintf("%s: not declared", name))
		case e.State != CapOn && e.State != CapPartial && e.State != CapOff:
			miss = append(miss, fmt.Sprintf("%s: state %q is not on, partial or off", name, e.State))
		case e.State != CapOn && strings.TrimSpace(e.Reason) == "":
			miss = append(miss, fmt.Sprintf("%s: %s with no reason", name, e.State))
		case name != CapStatus && e.Rung != "":
			miss = append(miss, fmt.Sprintf("%s: a rung %q, which only status declares", name, e.Rung))
		case name == CapStatus && e.Rung.Rank() < 0:
			miss = append(miss, fmt.Sprintf("%s: rung %q is not hooks, stream, process or none", name, e.Rung))
		case name == CapStatus && (e.State == CapOff) != (e.Rung == RungNone):
			miss = append(miss, fmt.Sprintf("%s: %s with rung %q: none is the rung of a status that is off, and only of that one", name, e.State, e.Rung))
		}
	}
	known := make(map[Capability]bool, len(Capabilities))
	for _, name := range Capabilities {
		known[name] = true
	}
	var unknown []string
	for name := range c {
		if !known[name] {
			unknown = append(unknown, fmt.Sprintf("%s: not a capability", name))
		}
	}
	slices.Sort(unknown)
	miss = append(miss, unknown...)
	if len(miss) == 0 {
		return nil
	}
	return errors.New("the runtime's capabilities: " + strings.Join(miss, "; "))
}

// OutputRewriteOff is what plan and doctor say of runtime, a runtime whose
// capabilities are s, when s lacks output-rewrite: skein's redaction at the
// tool call, which rewrites a tool's output before the model reads it,
// cannot run for it (G-529). It is "" for a runtime that holds it, so a
// runtime without it is never silently unprotected.
func OutputRewriteOff(runtime string, s CapabilitySet) string {
	if s.Has(CapOutputRewrite) {
		return ""
	}
	return "redaction at the tool call is off for " + runtime + ": it cannot rewrite a tool's output before the model reads it (G-529)"
}
