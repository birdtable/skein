package spec

import "context"

// What a Host does with an agent.
const (
	HostStart = "start"
	HostSleep = "sleep"
	HostPark  = "park"
)

// A HostAction is one action this machine was given for one of its agents:
// Do is HostStart, HostSleep or HostPark, and Reason is why.
type HostAction struct {
	Project, Agent, Do, Reason string
}

// HostHands are what a Host acts through on its own machine.
type HostHands interface { //nolint:iface // port: the Engine's worker implements it, and the Host's loop calls it, both outside this package
	// Running is whether each agent's session runs on this machine now,
	// read from the machine, never from a kept row. An agent it has no
	// entry for does not run.
	Running(ctx context.Context) (map[string]bool, error)
	// Carry carries one action out and says what it did.
	Carry(ctx context.Context, a HostAction) (string, error)
}

// A HostLoop is the Host's loop over one action: it carries a out through
// hands unless it is already so, and says what it did.
type HostLoop func(ctx context.Context, hands HostHands, a HostAction) (string, error)
