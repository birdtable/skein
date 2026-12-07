// Package hosting is the Host role's loop over the agents of its own
// machine (HOST-2): it compares what runs here with what this machine was
// given, and carries out each action that is not already so. It decides
// nothing about which agents should run: that is whoever gave the actions.
package hosting

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Outcome is what became of one action. Did says what was done, or why
// there was nothing to do; Err is an action that was not carried out.
type Outcome struct {
	Action spec.HostAction
	Did    string
	Err    error
}

// Apply carries out each of given through hands, in their order, and says
// what became of each. A start for an agent that runs here, and a sleep or
// a park for one that does not, is already so and nothing is done. An
// action that fails does not stop the rest. Where what runs here can't be
// read, no start is carried out, since it could be a second session; a
// sleep and a park go to the hands, which read the session they close.
func Apply(ctx context.Context, hands spec.HostHands, given []spec.HostAction) []Outcome {
	if len(given) == 0 {
		return nil
	}
	running, unread := hands.Running(ctx)
	// ran is what this call itself moved, over what was read before it
	ran := map[string]bool{}
	out := make([]Outcome, 0, len(given))
	for _, a := range given {
		o := Outcome{Action: a}
		runs, moved := ran[a.Agent]
		if !moved {
			runs = running[a.Agent]
		}
		known := moved || unread == nil
		switch {
		case a.Do != spec.HostStart && a.Do != spec.HostSleep && a.Do != spec.HostPark:
			o.Err = fmt.Errorf("%q is not a thing a Host does", a.Do)
		case a.Do == spec.HostStart && !known:
			o.Err = fmt.Errorf("what runs here is unread, so %s is not started: %w", a.Agent, unread)
		case a.Do == spec.HostStart && runs:
			o.Did = a.Agent + " runs here already"
		case a.Do != spec.HostStart && known && !runs:
			o.Did = a.Agent + " does not run here"
		default:
			o.Did, o.Err = hands.Carry(ctx, a)
			if o.Err == nil {
				ran[a.Agent] = a.Do == spec.HostStart
			}
		}
		out = append(out, o)
	}
	return out
}

// One is Apply over a single action, a spec.HostLoop.
func One(ctx context.Context, hands spec.HostHands, a spec.HostAction) (string, error) {
	o := Apply(ctx, hands, []spec.HostAction{a})[0]
	return o.Did, o.Err
}
