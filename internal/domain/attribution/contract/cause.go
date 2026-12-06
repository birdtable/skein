package contract

// What a step's cause is decided from, and the cause decided (12.1
// principle 8): every step's cost is one
// cause's share, the agent's own work, what skein put into the context, or a
// team hook's output.

// The step origins the runtime names, verbatim.
const (
	OriginHuman     = "human"     // a person typed it
	OriginPeer      = "peer"      // another session sent it
	OriginScheduled = "scheduled" // a schedule fired it
	OriginSystem    = "system"    // the runtime or a hook raised it
)

// The three owners of a step's cost.
const (
	KindWork   = "work"   // the agent's own prompt, reasoning and tools
	KindEngine = "engine" // what skein put into the context
	KindTeam   = "team"   // a team hook's output
)

// The engine's cause refs; a hook's and a command's ref
// carry the event or the command after the prefix.
const (
	RefBrief   = "brief"   // the session start's brief
	RefRefusal = "refusal" // a guard's refusal line
	RefNote    = "note"    // an inbox note
	RefMessage = "message" // a message skein delivered
	RefWake    = "wake"    // a turn a wake forced
	RefHook    = "hook:"   // a hook's own output, hook:<skein event>
	RefCLI     = "cli:"    // a command's output an agent read, cli:<command>
)

// A Step is what a step says about where it came from.
type Step struct {
	// Origin is the runtime's word for what started the step, verbatim.
	Origin string
	// Engine is the ref of what skein put into the step, "" for nothing:
	// one of the Ref words, a hook's or a command's with its name.
	Engine string
	// TeamHook is the name of the team hook whose output the step carries,
	// "" for none.
	TeamHook string
}

// A Cause is who owns a step's cost: Kind is one of the Kind words, and Ref
// the engine's ref or the team's hook:<name>, "" for work.
type Cause struct {
	Kind, Ref string
	// Unread is a cause decided without knowing the step's origin: work by
	// default, never charged to the engine on a guess.
	Unread bool
}

// String is the cause as kind:ref, or the kind alone for work.
func (c Cause) String() string {
	if c.Ref == "" {
		return c.Kind
	}
	return c.Kind + ":" + c.Ref
}
