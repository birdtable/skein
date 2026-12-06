package order

// The tool-call guards' slots, in order: protected
// paths, scope, irreversible tags, the ask guard, team hooks, the recorder.
// Each slot is a type of its own, which a guard joins by naming its slot in
// a method, so a guard put in another slot's place does not compile
// (TestAWrongSlotDoesNotCompile). Scope is a slot with no
// guard, and it keeps its place, so that the day it fills, nothing after
// it moves.

// The slots' names, in the order the runner follows.
const (
	SlotProtectedPaths   = "protected-paths"
	SlotScope            = "scope"
	SlotIrreversibleTags = "irreversible-tags"
	SlotAsk              = "ask"
	SlotTeamHooks        = "team-hooks"
	SlotRecorder         = "recorder"
)

// slots is the order: the runner asks the slots in it, and the order
// test holds it.
var slots = []string{SlotProtectedPaths, SlotScope, SlotIrreversibleTags, SlotAsk, SlotTeamHooks, SlotRecorder}

// ProtectedPaths is a guard of the protected-paths slot: it holds a call
// that reaches a path the roster protects.
type ProtectedPaths[C any] interface {
	Guard[C]
	ProtectedPathsSlot()
}

// Scope is a guard of the scope slot: it holds a call outside the
// agent's scope.
type Scope[C any] interface {
	Guard[C]
	ScopeSlot()
}

// IrreversibleTags is a guard of the irreversible-tags slot: it holds a
// call whose command is tagged irreversible, a push or a deploy.
type IrreversibleTags[C any] interface {
	Guard[C]
	IrreversibleTagsSlot()
}

// Ask is a guard of the ask slot: it holds a question to a person in a
// phase that runs unattended.
type Ask[C any] interface {
	Guard[C]
	AskSlot()
}

// TeamHooks is a guard of the team-hooks slot: the hooks a team declares.
type TeamHooks[C any] interface {
	Guard[C]
	TeamHooksSlot()
}

// Recorder is a guard of the recorder slot: it records the call and holds
// nothing, last, so it never writes a call an earlier guard stopped.
type Recorder[C any] interface {
	Guard[C]
	RecorderSlot()
}

// Slots are the tool-call guards, one field to a slot, each of the slot's
// own type. A nil field is an empty slot, which the runner skips.
type Slots[C any] struct {
	ProtectedPaths   ProtectedPaths[C]
	Scope            Scope[C]
	IrreversibleTags IrreversibleTags[C]
	Ask              Ask[C]
	TeamHooks        TeamHooks[C]
	Recorder         Recorder[C]
}

// guard is the guard in the slot named name, nil for an empty one.
func (s Slots[C]) guard(name string) Guard[C] {
	var g Guard[C]
	switch name {
	case SlotProtectedPaths:
		g = s.ProtectedPaths
	case SlotScope:
		g = s.Scope
	case SlotIrreversibleTags:
		g = s.IrreversibleTags
	case SlotAsk:
		g = s.Ask
	case SlotTeamHooks:
		g = s.TeamHooks
	case SlotRecorder:
		g = s.Recorder
	}
	return g
}
