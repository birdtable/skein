package spec

import (
	"context"
	"errors"
	"time"
)

// The Command call's paths on skein-engine's socket. A command posts its
// Command to EngineApplyPath and waits on EngineAppliedPath/<id> for what
// was done; the fleet's worker waits on EnginePendingPath for the next
// Command and posts what it did to EngineAppliedPath. skein-engine holds
// each Command and hands it on: it plans and applies none.
const (
	EngineApplyPath   = "/apply"
	EngineAppliedPath = "/applied"
	EngineLandedPath  = "/landed"
	EnginePendingPath = "/pending"
)

// EngineWaitMost is the longest a call on the socket is held open for an
// answer: a Command taken, or a Command done.
const EngineWaitMost = 50 * time.Second

// EngineCommandBound is how long a command waits for its Command to be
// done, the round's own bound: a Command no worker took by then is let
// go, never applied, so the command's "not ready" stays true.
const EngineCommandBound = 60 * time.Second

// EngineApplyEach is how long a command waits, once its Command is taken,
// for each action of its plan: a start with a clone, or up starting many,
// takes longer than the bound, and a Command not taken is answered by then.
const EngineApplyEach = 5 * time.Minute

// EngineCommandHeld is how long the engine holds a Command and its answer
// from its arrival, for a caller that does not come back for it.
const EngineCommandHeld = 15 * time.Minute

// ErrEngineNoWorker is a Command the engine did not take: a fleet it does
// not own, one whose worker is not asking, another contract, a Command it
// could not read, or an engine that does not serve the call. Nothing was
// handed on, so the command refuses.
var ErrEngineNoWorker = errors.New("skein-engine has no worker for that fleet")

// EngineCommand is one acting command of a person or an agent, for the
// worker of Fleet to plan again and apply. Plan is the digest of the
// actions the caller was shown, so the worker applies only those (R1);
// Caller is the agent that ran it, as SKEIN_AGENT named it, "" for a
// person, so the worker applies it as that caller and not as itself. File
// is the roster the caller planned from, by its full path: the engine
// takes the Command where it owns Fleet with that file, or does not own
// Fleet, whose worker then runs it from that file and in Env, over the
// engine's own: the caller's environment, as an up --watch carries it. A
// fleet the engine owns has its worker's environment, and its Command is
// handed on without one. Env is never logged. ID is the engine's, set as it
// takes the Command.
type EngineCommand struct {
	Contract int               `json:"contract"`
	ID       string            `json:"id,omitempty"`
	Fleet    string            `json:"fleet"`
	File     string            `json:"file,omitempty"`
	Command  string            `json:"command"`
	Args     map[string]string `json:"args,omitempty"`
	Plan     string            `json:"plan"`
	Caller   string            `json:"caller"`
	Env      map[string]string `json:"env,omitempty"`
}

// What the engine tells a fleet's worker in answer to its ask, in an
// EngineCommand's Command with no ID, where the worker takes its fleet to be
// kept and it is not, or the other way about: nothing to do or to answer.
const (
	EngineSaysKept    = "kept"
	EngineSaysNotKept = "not kept"
)

// EngineQueued answers a Command the engine took, or one not done yet,
// with Landed, the actions its worker said it has done so far, in order.
type EngineQueued struct {
	Contract int            `json:"contract"`
	ID       string         `json:"id"`
	Landed   []EngineAction `json:"landed,omitempty"`
}

// EngineLanded is what a worker has done so far of Command ID, which it is
// still applying: every action from the first, in order.
type EngineLanded struct {
	Contract int            `json:"contract"`
	ID       string         `json:"id"`
	Actions  []EngineAction `json:"actions"`
}

// EngineAction is one action of a Command's plan and what came of it:
// done, refused or failed, with its reason.
type EngineAction struct {
	Action  string `json:"action"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
	// Agent is the agent the action is of, where it is one agent's: what a
	// --json run's line for it is named by. Empty from a worker of a
	// release before it, and for an action of no one agent.
	Agent string `json:"agent,omitempty"`
}

// The outcomes of an EngineAction.
const (
	EngineActionDone    = "done"
	EngineActionRefused = "refused"
	EngineActionFailed  = "failed"
	// EngineActionNotTaken is a Command no worker took within
	// EngineCommandBound: nothing of it was applied.
	EngineActionNotTaken = "not taken"
	// EngineActionNotAnswered is a Command whose worker took it and ended
	// before it said it is done: it may be partly applied.
	EngineActionNotAnswered = "not answered"
)

// EngineApplied is what a worker did with Command ID: each action and its
// outcome, and Code, the exit code the command ends on. Replan is the new
// plan, its lines, where the fleet moved since the caller's plan, and
// then nothing was applied. Declined is why the worker took nothing on,
// where the caller's command reads what the worker's would not (its config
// folder, its Claude home): nothing was applied, so the command applies
// its own round.
type EngineApplied struct {
	Contract int            `json:"contract"`
	ID       string         `json:"id"`
	Actions  []EngineAction `json:"actions"`
	Replan   []string       `json:"replan,omitempty"`
	Declined string         `json:"declined,omitempty"`
	Code     int            `json:"code"`
}

// EngineCommands is the worker's side of the Command call, as the engine's
// client gives it: Pending waits up to wait for the next Command for
// fleet, or the engine's word that the fleet is kept or not, where that is
// not what kept says (EngineSaysKept); false where neither came. Landed
// says what was done so far with the Command id, which is not done, and
// Done what was done with a Command.
type EngineCommands interface { //nolint:iface // port: the engine's client implements it and the worker calls it, outside this package
	Pending(ctx context.Context, fleet string, kept bool, wait time.Duration) (EngineCommand, bool, error)
	Landed(ctx context.Context, id string, so []EngineAction) error
	Done(ctx context.Context, a EngineApplied) error
}
