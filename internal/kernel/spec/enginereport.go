package spec

import (
	"context"
	"time"
)

// The read of what a fleet's agents did over a span from skein-engine's
// rows, for the morning report: every session of the span, not only the one
// an agent is bound to now.

// EngineReportPath is the read's path.
const EngineReportPath = "/report"

// ReportAsk asks for what each agent of the fleet Project did from From to
// To, inclusive. WakeWithin is how near to a session's start a note's
// delivery is for the note to have woken it, [report] wake_within; 0 is a
// minute. After, where set, asks for the agents named after it alone: the
// door's next page, after the last agent of the one before; ReportRows
// reads every agent whatever it says.
type ReportAsk struct {
	Contract   int           `json:"contract"`
	Project    string        `json:"project"`
	From       time.Time     `json:"from"`
	To         time.Time     `json:"to"`
	WakeWithin time.Duration `json:"wake_within"`
	After      string        `json:"after,omitempty"`
}

// A ReportSession is one main session of an agent that ran in the span.
// Sent are the messages it sent in the span with their text, read from its
// transcript by the Engine; SentUnread is why they could not be, "" when
// they were. Woke is whether held notes were its first prompt: a note
// delivered to it within the ask's WakeWithin of its start, the start inside
// the span.
// Transcript is the store's path of it, for the door alone: it never leaves
// the Engine.
type ReportSession struct {
	ID         string       `json:"id"`
	Started    time.Time    `json:"started"`
	Transcript string       `json:"-"`
	Sent       []ReportSent `json:"sent"`
	SentUnread string       `json:"sent_unread,omitempty"`
	Woke       bool         `json:"woke,omitempty"`
}

// A ReportSent is one message a session sent: to whom, when, and its text.
type ReportSent struct {
	To   string    `json:"to"`
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// A ReportAgent is one agent's span: its main sessions, the four token
// counts of every call of its sessions and their subagents in the span,
// Unread the calls one of whose counts was not read, which add nothing
// (unread, never 0), Kinds its tokens in the span by the kind of action
// that spent them, and Notes the notes delivered to its sessions in the
// span.
type ReportAgent struct {
	Agent      string          `json:"agent"`
	Sessions   []ReportSession `json:"sessions"`
	Input      int64           `json:"input"`
	Output     int64           `json:"output"`
	CacheRead  int64           `json:"cache_read"`
	CacheWrite int64           `json:"cache_write"`
	Unread     int64           `json:"unread"`
	Kinds      []ReportKind    `json:"kinds"`
	Notes      int64           `json:"notes"`
}

// A ReportKind is a row of kind_tokens_v over the span: an agent's tokens
// spent by one kind of action on one model and effort, the calls' own, ""
// where a call did not record it. Tool names an unclassed action. In sums
// the shares that were read, and InUnread counts those that were not, which
// add nothing.
type ReportKind struct {
	Kind     string  `json:"kind"`
	Tool     string  `json:"tool,omitempty"`
	Model    string  `json:"model"`
	Effort   string  `json:"effort"`
	Actions  int64   `json:"actions"`
	Out      float64 `json:"out_tokens"`
	In       float64 `json:"in_tokens"`
	InUnread int64   `json:"in_unread"`
}

// EngineReportRows answers it, an agent's row each, by agent: a page of
// them up to DoorPageBytes unless its one agent is larger. More says agents
// follow the last of these, which the next page reads after.
type EngineReportRows struct {
	Contract int           `json:"contract"`
	Agents   []ReportAgent `json:"agents"`
	More     bool          `json:"more,omitempty"`
}

// ReportRows reads a fleet's span from its rows: each session's Sent is left
// for the door, which reads it from the session's transcript.
type ReportRows interface { //nolint:iface // port: the store implements it and the door calls it, outside this package
	Report(ctx context.Context, q ReportAsk) ([]ReportAgent, error)
}

// EngineReport is the same read through skein-engine's socket: a socket that
// does not answer is ErrEngineDown, a fleet it does not own
// ErrEngineNotOwned.
type EngineReport interface { //nolint:iface // port: the engine's client implements it and the report calls it, outside this package
	Report(ctx context.Context, q ReportAsk) ([]ReportAgent, error)
}
