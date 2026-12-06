// Package contract holds the values other packages take from
// internal/domain/attribution: the facts a run boundary is read from and the
// boundary decided. It imports only the standard library (7.7 rule 1), so a
// feeder that asks where a run ends never takes the rule's inside with it.
package contract

// Facts are what one event says about the work it belongs to. The run is
// decided by three of them, the agent, the work item and the configuration
// version (ruling 4); Session and Parent say how the session came, a resume
// or a subagent spawn, and decide nothing, since a run spans sessions.
type Facts struct {
	// Agent is the roster's name of the agent the event is from.
	Agent string
	// Item is the work item, as the team's pattern names it: "" when the
	// event names none, and the run is then unattributed.
	Item string
	// Config is the configuration version the agent ran under (11.3).
	Config string
	// Session is the runtime's session id; Parent is the session that
	// spawned it, "" for a main session.
	Session, Parent string
}

// Why a boundary was decided, one word each, for the record and the plan.
const (
	WhyFirst   = "first"          // no run before it
	WhySame    = "same"           // same agent, item and configuration version
	WhyAgent   = "agent changed"  // another agent's work is another run
	WhyItem    = "item changed"   // another work item, or none where there was one
	WhyConfig  = "config changed" // the same item under a new configuration version
	WhyNoItems = "unattributed"   // no item on either side: the unattributed run goes on
)

// A Boundary is where an event falls: in the run before it, or a new one.
type Boundary struct {
	// New is a new run starting at the event.
	New bool
	// Item is the run's work item: always the event's own, "" for an
	// unattributed run, never the previous run's carried over.
	Item string
	// Unattributed is a run with no work item (009 D10): kept, never guessed.
	Unattributed bool
	// Why is one of the Why words.
	Why string
}
