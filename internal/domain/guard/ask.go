package guard

// The ask guard's decision: in a
// state marked unattended, a question to a person is refused to every agent
// the phase's ask list leaves out, with the unattended reason, and anything
// unread refuses. It reads nothing: the hook reads the roster and the phase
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
}

// A Decision is a hook guard's answer: refuse with a reason, or let the call
// through; Held is whether the call was one the guard holds at all, which
// is recorded either way.
type Decision struct {
	Deny bool
	Held bool
	// Digest is the rate guard's: the message is not sent as it is, and
	// is held in the receiver's inbox instead, with the others past the limit.
	Digest bool
	Reason string
}

// Ask is the ask guard's decision on in, from the state. It
// fails closed: an unread payload, roster or state refuses, since an unread
// state may be unattended, and so does a state the roster has no table for.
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
	case phase.MayAsk(in.State, in.Agent, in.Kind):
		return Decision{Held: in.State.Unattended, Reason: "phase " + in.State.Name + " lets " + in.Agent + " ask"}
	}
	return Decision{Deny: true, Reason: fmt.Sprintf("%s (skein: phase %s, %s)", in.Words, in.State.Name, in.State.Decision)}
}
