package guard

// The ask guard's decision: in a
// state marked unattended, a question to a person is refused to every agent
// the phase's ask list leaves out, with the unattended reason, and anything
// unread refuses. A question from an agent the ask list names, or from one
// with no lead to send it to, is recorded instead, and the agent goes on
// with its own default: it waits for a person only where its ask mode is
// block. It reads nothing: the hook reads the roster and the phase
// and hands them in as values.

import (
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/domain/phase"
)

// AskTool is the runtime's tool that asks a person a question.
const AskTool = "AskUserQuestion"

// A HookPhase is the phase as a hook guard reads it, fetched fresh by the
// caller: a guard never takes a stale reading.
type HookPhase struct {
	// Configured is false for a project with no [phase]: always building.
	Configured bool
	// Err is why the phase is unread; a guard refuses on it.
	Err error
	// Name and Decision are the phase file's phase and decision.
	Name, Decision string
	// Unattended is a phase that runs with nobody watching.
	Unattended bool
	// Ask are the agents and kinds the phase lets ask a person, and Repos
	// the repos it lets a gated command reach; "*" is any.
	Ask, Repos []string
	// Holds are the phase file's push holds (hold.go).
	Holds []Hold
}

// allows is whether list lets v: a "*" lets anything, and an empty v
// nothing else.
func allows(list []string, v string) bool {
	return slices.Contains(list, "*") || (v != "" && slices.Contains(list, v))
}

// An AskInput is what the ask guard decides on.
type AskInput struct {
	// Tool is the tool the session is about to call.
	Tool string
	// Payload is why the hook's payload could not be read, nil when it was.
	Payload error
	// Roster is why the roster could not be read, nil when it was; the
	// state is then not read.
	Roster error
	// Agent is the session's agent, and Kind its role, "" for none.
	Agent, Kind string
	// Configured is false for a project with no [phase]: always building,
	// and nothing asked is held.
	Configured bool
	// StateErr is why the state is unread; the guard refuses on it.
	StateErr error
	// State is the live state and what it allows (domain/phase), fetched
	// fresh by the caller: a guard never takes a stale reading.
	State phase.State
	// Words are what a refusal opens with, the unattended reason word for
	// word, which the brief also tells the session (brief.Unattended): the
	// caller hands them in, so this package names no other domain's words.
	Words string
	// NoLead is an agent with no lead to send its question to: the top of
	// its chain, whose question is recorded rather than refused.
	NoLead bool
	// Block is an ask mode of block: a question the state lets the agent
	// ask waits for a person, where the default records it.
	Block bool
	// Recorded are what a recorded question's refusal says, the brief's
	// words for it (brief.Recorded), handed in as Words are.
	Recorded string
}

// A Decision is a hook guard's answer: refuse with a reason, or let the call
// through; Held is whether the call was one the guard holds at all, which
// is recorded either way. Record is a question refused only because it is
// recorded for a person, the agent going on: where it cannot be recorded,
// the caller lets it through instead, and it waits.
type Decision struct {
	Deny   bool
	Held   bool
	Record bool
	// Digest is the rate guard's: the message is not sent as it is, and
	// is held in the receiver's inbox instead, with the others past the limit.
	Digest bool
	Reason string
	// Hold is the push hold that refused, by its id: the gate's.
	Hold string
}

// Ask is the ask guard's decision on in, from the state. It
// fails closed: an unread payload, roster or state refuses, since an unread
// state may be unattended, and so does a state the roster has no table for.
// In an unattended state, a question the ask list lets through, or one from
// an agent with no lead, is recorded, unless the agent's ask mode is block
// and the list lets it ask.
func Ask(in AskInput) Decision {
	deny := func(why string) Decision {
		return Decision{Deny: true, Reason: in.Words + " (skein: " + why + ")"}
	}
	switch {
	case in.Payload != nil:
		return deny("the hook's payload could not be read, so the question is refused: " + in.Payload.Error())
	case in.Tool != AskTool:
		return Decision{}
	case in.Roster != nil:
		return deny("the roster could not be read, and an unread phase may be unattended: " + in.Roster.Error())
	case !in.Configured:
		return Decision{}
	case in.StateErr != nil:
		return deny("the phase could not be read, and an unread phase may be unattended: " + in.StateErr.Error())
	case !in.State.Known || !in.State.Unattended:
		if phase.MayAsk(in.State, in.Agent, in.Kind) {
			return Decision{Reason: "phase " + in.State.Name + " lets " + in.Agent + " ask"}
		}
	case phase.MayAsk(in.State, in.Agent, in.Kind) && in.Block:
		return Decision{Held: true, Reason: "phase " + in.State.Name + " lets " + in.Agent + " ask, and its ask mode is block"}
	case phase.MayAsk(in.State, in.Agent, in.Kind) || in.NoLead:
		return Decision{Deny: true, Held: true, Record: true, Reason: fmt.Sprintf("%s (skein: phase %s, %s)", in.Recorded, in.State.Name, in.State.Decision)}
	}
	return Decision{Deny: true, Reason: fmt.Sprintf("%s (skein: phase %s, %s)", in.Words, in.State.Name, in.State.Decision)}
}
