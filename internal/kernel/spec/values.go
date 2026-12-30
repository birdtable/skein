package spec

// The values that cross the Runtime and Launcher ports (L0):
// a runtime's own block of a kind's config, what it reports of a session,
// and a hook event. Each is in skein's words; the vendor's arrive as data.

import "time"

// A Block is a runtime's part of a kind's config (`[runtime.claude]`):
// the roster carries it unparsed, and only the runtime it names reads it
// (ParseBlock, Check).
type Block struct {
	Runtime string
	Raw     []byte
}

// A Confidence is how an Observation was come by: what the runtime
// reported of itself is surer than what was inferred from its files or
// the process table, and an Unknown one was not read at all (R5).
type Confidence int

// The confidences, least sure first.
const (
	Unknown Confidence = iota
	Inferred
	Reported
)

// An Observation is what a runtime, or a launcher that observes, reports
// of the session a handle names: its state in the runtime's own words,
// when that was so, and how sure the reading is. Note is the vendor's
// detail, carried as data and never parsed above L1.
type Observation struct {
	Handle     string
	State      string
	At         time.Time
	Confidence Confidence
	Note       string
}

// Read says whether the observation says anything: one with no state or
// an Unknown confidence is a session whose reports could not be read,
// which is unknown and never idle (R5).
func (o Observation) Read() bool {
	return o.State != "" && o.Confidence != Unknown
}

// An Event is one hook event as the runtime's ParseEvent hands it on: its
// kind in skein's words, the session that raised it, when, what it says,
// and the runtime's own payload, unparsed, for the spool to keep whole. A
// field the runtime leaves out is empty, and Background is -1 for a count
// it did not give (R5: unread, never 0).
type Event struct {
	Kind    string
	Session string
	At      time.Time
	Raw     []byte

	Cwd          string
	Transcript   string
	Source       string // a session start's: startup, resume, clear, compact, fork
	Model        string
	Tool         string // the tool a step calls
	ToolUse      string
	Command      string // the command line of a shell tool, "" for another tool
	CommandRead  bool   // the tool's input was read and says what Command is, or that it runs none
	Target       string // the path, pattern or receiver of any other tool, unclipped
	Send         Send   // a message tool's receiver and text
	Prompt       string // what the person typed
	Typed        string // Prompt as a typed command of skein's reads: /skein:focus 1h
	CommandName  string // the typed command's name, as the runtime resolved it
	CommandArgs  string
	Notification string // a notification's type
	StopActive   bool
	Background   int // the background tasks a stop lists, -1 unread
	Error        string
	// OtherAccount is a failed turn that ended because the session belongs to
	// an account the machine has left: its next message asks which to use.
	OtherAccount bool
	File         string // the file a FileChanged names
	Trigger      string
	Reason       string
	Agent        string // a subagent's id and type
	AgentType    string
	// PrintMode is a session that answers one prompt and ends, so what
	// would wake it is never read: the runtime's reading, not the payload's.
	PrintMode bool
	// Result is a finished tool call's response, measured and dropped: nil
	// when the payload carries none (R5: unread, never 0 bytes).
	Result *ToolResult
	// Check is a finished call that set or dropped a scheduled check.
	Check ScheduledCheck
	// Output is the text of a finished tool call's response, as the model
	// reads it: a string response, or a shell tool's stdout then its stderr.
	// It is held in memory for the redaction at the tool call and never
	// written to the spool (12.1 principle 3); "" when the response has no
	// text to read.
	Output string
}

// A ScheduledCheck is a one-shot the session set for itself, ID, At and
// Prompt, or the Dropped id of one it cancelled. A recurring one is neither.
type ScheduledCheck struct {
	ID, Prompt, Dropped string
	At                  time.Time
}

// A ToolResult is what skein keeps of a tool's response: its size and
// whether it says it failed, never its content (12.1 principle 3).
type ToolResult struct {
	Bytes int
	OK    bool
}

// A Send is a message tool's call: to whom, and what.
type Send struct {
	To             string
	Message        string
	NotifyWhenIdle bool
	Summary        string
}
