package door

// The machine Command, fleet "": the one thing of the machine the engine
// holds is its own life, so it applies this Command itself, to a person
// only, and answers it as a worker answers a fleet's. It ends once the
// command has taken the answer, or machineExit after taking the Command.

import (
	"crypto/rand"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// machineExit is how long an engine told to stop waits for the command to
// take the answer.
const machineExit = 5 * time.Second

// takeMachine holds m, a machine Command, with its answer already made, for
// an engine that owns owned: refused where an agent sent it or it names
// another command, and not applied, with the fleets as Replan, where they
// are not the ones its plan was made of.
func (c *commands) takeMachine(m spec.EngineCommand, owned []spec.EngineFleet) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stop == nil || m.Command != spec.EngineCommandStop {
		return "", fmt.Errorf("%w: this engine applies no machine Command %q", spec.ErrEngineNoWorker, m.Command)
	}
	now := c.now()
	c.forget(now)
	m.ID = rand.Text()
	a := spec.EngineApplied{Contract: spec.ContractVersion, ID: m.ID}
	act := spec.EngineAction{Action: m.Command, Outcome: spec.EngineActionDone}
	switch {
	case m.Caller != "":
		act.Outcome, act.Reason = spec.EngineActionRefused, m.Caller+" is an agent, and only a person stops the Engine"
		a.Code = ending.Code(ending.Refused)
	case m.Plan != spec.EngineMachinePlan(owned):
		act.Outcome, act.Reason = spec.EngineActionRefused, "the fleets on this machine changed since the plan, so nothing was stopped"
		a.Code = ending.Code(ending.NotReady)
		for _, f := range owned {
			a.Replan = append(a.Replan, f.Name)
		}
	}
	a.Actions = []spec.EngineAction{act}
	h := &held{cmd: m, at: now, done: make(chan struct{}), applied: a}
	close(h.done)
	c.byID[m.ID] = h
	if act.Outcome == spec.EngineActionDone {
		h.ends = true
		time.AfterFunc(c.exitIn, c.stop)
	}
	return m.ID, nil
}
