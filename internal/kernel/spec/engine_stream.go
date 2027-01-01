package spec

import (
	"context"
	"time"
)

// EngineStreamPath is where skein-engine's socket streams its commits, one
// JSON line a Moved, from after the cursor its query names.
const EngineStreamPath = "/stream"

// A StreamCursor is a place in skein-engine's stream of commits: Run is the
// engine process that counted it, and Seq its count of commits so far. A
// caller keeps it and hands it back, and never reads into it. The zero
// StreamCursor is the stream's start: what commits from now on.
type StreamCursor struct {
	Run string `json:"run,omitempty"`
	Seq int64  `json:"seq,omitempty"`
}

// A Moved says that Table of the fleet Project moved, and where in the
// stream: never the rows, which a reader reads through the Read API. A
// Table of "" is "read the whole fleet again": what a reader is told for
// each fleet the engine owns when its cursor can't be resumed, as after the
// engine restarted, or past what the engine still keeps.
//
// Agent and What name what moved where the write knows it, so a reader can
// tell a move that concerns it from one that does not without reading a
// row: a ledger line's agent and action (Table "ledger"), an event's agent
// and kind (Table "events"), the agent a note is held for (Table "inbox").
// Both are "" where the write names neither, and Agent is "" for a fleet's
// own line or event. At is an event's own time, which one taken in late is
// well behind, and Source a session's start's, as the runtime says it
// (SourceCompact); both are absent from any other move. Machine and Line are
// a ledger line's: whose chain it is on and its seq there, the last where
// several lines are told as one. By is the message whose write moved the
// bindings, as skein-database tells it to the Engine: none for a move of any
// other table, for one no message made, and in the Engine's own stream.
type Moved struct {
	Project string       `json:"project"`
	Table   string       `json:"table"`
	Agent   string       `json:"agent,omitempty"`
	What    string       `json:"what,omitempty"`
	At      time.Time    `json:"at,omitzero"`
	Source  string       `json:"source,omitempty"`
	Machine string       `json:"machine,omitempty"`
	Line    uint64       `json:"line,omitempty"`
	By      SentWrite    `json:"by,omitzero"`
	Cursor  StreamCursor `json:"cursor"`
}

// SourceCompact is the source of a session start a compaction made: the
// session goes on, and so does the turn it was in.
const SourceCompact = "compact"

// The tables a Moved names that a reader tells apart by What.
const (
	MovedLedger = "ledger" // What is the line's action
	MovedEvents = "events" // What is the event's kind
	// MovedReading is no commit: a read found the fleet's reading stale.
	MovedReading = "reading"
)

// MovedReplaced is the What of a Moved of Table "" that says why the fleet,
// or the machine for Project "", is read again: a restore put a backup in its
// database's place, so what a reader kept or queued is of the one before.
const MovedReplaced = "replaced"

// The tables a Moved names that the engine holds in memory, and reads again
// once one is named. A commit that writes such a row names its table,
// whatever else it writes.
const (
	MovedBindings    = "bindings"
	MovedAgentStates = "agent_state"
	MovedAgentShown  = "agent_shown"
	MovedLaunches    = "launches"
	MovedConfigs     = "agent_configs" // a start's config, and which one an agent was last started with
	MovedHolds       = "holds"
)

// The tables a Moved names that the engine's own waits sleep on.
const (
	MovedInbox      = "inbox"       // a note held, its Agent named, or one handed out or let go
	MovedHostTimers = "host_timers" // a Host's timer set or dropped
)

// EngineStream follows skein-engine's commits after a cursor: a Moved for
// each table of each owned fleet that moved, in order, on a channel closed
// when ctx ends or the engine stops. A reader slower than the commits is
// never waited for: what it has not taken folds into one Moved per fleet
// and table, the latest.
type EngineStream interface {
	Follow(ctx context.Context, after StreamCursor) (<-chan Moved, error)
}

// A CommitStream is an EngineStream that the one holding the databases feeds:
// Moved puts a commit of project's on it, never waiting on a reader, and Stop
// ends every reader and refuses a Follow after it.
type CommitStream interface { //nolint:iface // port: the database socket implements it and the engine is handed it, outside this package
	EngineStream
	Moved(project string, moved []Moved)
	Stop()
}
