package spec

// The hook's side of the Runtime port: a hook
// hands the runtime's bytes to ParseEvent, decides in skein's words, and
// hands the answer to Encode, which writes it in the runtime's own shape.
// skein names no runtime's JSON above the runtime.

import (
	"io"
	"time"
)

// A Reply is a hook's answer in skein's words, whichever runtime reads it.
// A field left empty says nothing, and a zero Reply is a hook that let the
// event pass.
type Reply struct {
	// Brief is the text a session start adds to the agent's context.
	Brief string
	// Watch are the files the runtime is to watch and say when they change:
	// the inbox a note or a stand-down is delivered through.
	Watch []string
	// Path are the folders a session start puts first on the PATH of the
	// session's commands: the forge program's shim's.
	Path []string
	// Deny is why a tool call is refused; "" lets it through.
	Deny string
	// Wake is the text that wakes an idle session: a held note, a stand-down.
	Wake string
	// StopBlock is why a stop is held until the session stands down.
	StopBlock string
	// StopContext is what a stop brings the session that does not hold it:
	// the stop goes on, the session works with these words, and no error is
	// named. It is for news; StopBlock is for what must be done first.
	StopContext string
	// Context is one line added to the agent's context beside the event.
	Context string
	// ToolOutput is a tool's output rewritten before the model reads it;
	// nil, or an empty Text, leaves the output as the tool gave it.
	ToolOutput *ToolOutput
	// Exit is the hook's exit code, 0 for one that ran.
	Exit int
}

// A ToolOutput is a tool's output as a rule rewrote it, in skein's words:
// the runtime writes it back in the tool's own shape, or not at all for a
// shape it does not know.
type ToolOutput struct {
	// Tool is the tool whose output it is, as the runtime names it: Bash.
	Tool string
	// Text is the output with what the rules cleared replaced.
	Text string
	// Rules are the rules that fired, by id, in the order they did.
	Rules []string
}

// An EdgeRuntime is a runtime as a hook meets it: what one of its hook
// events says, and how one of skein's answers is written back to it.
// kernel/seam holds them by the runtime's name.
type EdgeRuntime interface {
	// ParseEvent is raw, the event's bytes as the runtime wrote them, in
	// skein's words, its payload kept whole.
	ParseEvent(raw []byte) (Event, error)
	// Encode writes r as the answer to the event named event, in the shape
	// the runtime reads for it.
	Encode(event string, r Reply, w io.Writer) error
}

// An Edge is one call skein made outside itself, as the spool carries it in
// an event of kind Kind(adapter, op): which
// adapter and operation, at what, when, for how long, what crossed, and how
// it ended.
type Edge struct {
	Adapter string `json:"adapter"`
	Op      string `json:"op"`
	// Target is what the call reached, redacted by the adapter before it is
	// set: a host, or a path's digest, never a path, a query or a token.
	Target string    `json:"target,omitempty"`
	Start  time.Time `json:"start"`
	// Duration is how long the call took, as nanoseconds in its JSON.
	Duration time.Duration `json:"duration_ns"`
	// BytesIn and BytesOut are what crossed each way; nil is not counted,
	// never 0, so an unread count is not read as nothing crossed.
	BytesIn  *int64  `json:"bytes_in,omitempty"`
	BytesOut *int64  `json:"bytes_out,omitempty"`
	Outcome  Outcome `json:"outcome"`
	// Reason is a code a failed or refused call ends with, such as timeout
	// or auth; "" for ok.
	Reason string `json:"reason,omitempty"`
}

// An Outcome is how an outside call ended.
type Outcome string

// The three outcomes: it ran and answered; it ran and failed; skein held it
// back before it ran.
const (
	OutcomeOK      Outcome = "ok"
	OutcomeFailed  Outcome = "failed"
	OutcomeRefused Outcome = "refused"
)

// Valid is whether o is one of the three.
func (o Outcome) Valid() bool {
	return o == OutcomeOK || o == OutcomeFailed || o == OutcomeRefused
}

// EdgeKindPrefix begins every edge event's kind.
const EdgeKindPrefix = "skein.edge."

// Kind is the event kind of an outside call: skein.edge.<adapter>.<op>.
func Kind(adapter, op string) string { return EdgeKindPrefix + adapter + "." + op }

// Kind is e's event kind.
func (e Edge) Kind() string { return Kind(e.Adapter, e.Op) }
