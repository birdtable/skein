package doctor

import "github.com/birdtable/skein/internal/kernel/spec"

// GuardsFix is what a person does about a guard an agent's runtime cannot hold.
const GuardsFix = "move the agent to a runtime that declares the guard, or accept the gap in the roster"

// GuardsRefuse says what doctor does about it: nothing (check:d011).
const GuardsRefuse = "nothing is refused here: the agent still starts without the guard"

// An Agent is one agent of the roster as the guards finding reads it: its name, its runtime's
// declaration, and the guards its configuration turns on, nil for every guard.
type Agent struct {
	Name string
	Caps spec.Caps
	Uses []spec.Capability
}

// An Unheld is a guard an agent's runtime cannot hold, and why: the shape of the roster's rule
// (roster.CannotHold) as doctor reads it, so the layer that wires doctor hands the rule in.
type Unheld struct {
	Guard  spec.Capability
	Reason string
}

// A CannotHold is the rule: each guard in uses that caps does not hold on, in the rule's order.
type CannotHold func(caps spec.Caps, uses []spec.Capability) []Unheld

// A GuardFinding is one guard one agent's runtime cannot hold, why, and what to do about it.
type GuardFinding struct {
	Agent  string
	Guard  spec.Capability
	Reason string
	Fix    string
	Refuse string
}

// Guards is a finding for each guard each agent cannot hold, by the rule given: the
// agents in the order given, each one's guards in the rule's order, and none when every
// runtime holds every guard its agent uses.
func Guards(agents []Agent, rule CannotHold) []GuardFinding {
	var out []GuardFinding
	for _, a := range agents {
		for _, u := range rule(a.Caps, a.Uses) {
			out = append(out, GuardFinding{Agent: a.Name, Guard: u.Guard, Reason: u.Reason, Fix: GuardsFix, Refuse: GuardsRefuse})
		}
	}
	return out
}
