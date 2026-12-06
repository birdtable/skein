// Package fact is what a feeder hands the index: one value
// per thing a source said, at the grain the source records it. It is a leaf:
// the transcript parser, the spool and the ledger build these, and the index
// writes them, so neither side imports the other. Its layer is L0, by its directory, as every layer may import it.
//
// Every fact carries Offset, the byte where its line starts in the file it
// was read from; the index adds the file. Every fact, and the FileID, carries
// Machine, the machine that observed it, so two machines' rows are told
// apart in one store; a fact with none fails
// Validate. No field holds text Claude wrote: counts, times, ids, and a
// name, a label or a target already redacted.
package fact

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Facts are what one stretch of one file said.
type Facts struct {
	Sessions     []Session
	Totals       []Total
	Prompts      []Prompt
	Calls        []Call
	Actions      []Action
	Messages     []Message
	Events       []Event
	Compactions  []Compaction
	Failures     []Failure
	Work         []Work
	Outcomes     []Outcome
	Commits      []Commit
	PRs          []PR
	SkeinActions []SkeinAction
	Received     []Received
	Backgrounds  []Background
	Starts       []Start
	RunNows      []RunNow
	JobTakes     []JobTake
	ForgeCalls   []ForgeCall

	// Fields this build does not read. They are named so that
	// no version renames a field another has already used, and nothing
	// fills them.
	Steps     []Step
	Artifacts []Artifact
	Proofs    []Proof
	Decisions []Decision
	Links     []Link
	CostLines []CostLine
}

// Empty is true when f holds no fact.
func (f Facts) Empty() bool {
	return len(f.Sessions)+len(f.Totals)+len(f.Prompts)+len(f.Calls)+len(f.Actions)+len(f.Messages)+len(f.Events)+
		len(f.Compactions)+len(f.Failures)+len(f.Work)+len(f.Outcomes)+len(f.Commits)+len(f.PRs)+len(f.SkeinActions)+
		len(f.Received)+len(f.Backgrounds)+len(f.Starts)+len(f.RunNows)+len(f.JobTakes)+len(f.ForgeCalls)+
		len(f.Steps)+len(f.Artifacts)+len(f.Proofs)+len(f.Decisions)+len(f.Links)+len(f.CostLines) == 0
}

// Validate is nil when every fact in f names the machine that observed it,
// and otherwise names each slice holding one that does not, with the first
// such fact's index: Sessions[0] names no machine. A machine of spaces
// alone is none. The feeder that refuses such facts is the next step
// nothing here guesses a machine.
func (f Facts) Validate() error {
	return errors.Join(
		machines("Sessions", f.Sessions, func(v Session) string { return v.Machine }),
		machines("Totals", f.Totals, func(v Total) string { return v.Machine }),
		machines("Prompts", f.Prompts, func(v Prompt) string { return v.Machine }),
		machines("Calls", f.Calls, func(v Call) string { return v.Machine }),
		machines("Actions", f.Actions, func(v Action) string { return v.Machine }),
		machines("Messages", f.Messages, func(v Message) string { return v.Machine }),
		machines("Events", f.Events, func(v Event) string { return v.Machine }),
		machines("Compactions", f.Compactions, func(v Compaction) string { return v.Machine }),
		machines("Failures", f.Failures, func(v Failure) string { return v.Machine }),
		machines("Work", f.Work, func(v Work) string { return v.Machine }),
		machines("Outcomes", f.Outcomes, func(v Outcome) string { return v.Machine }),
		machines("Commits", f.Commits, func(v Commit) string { return v.Machine }),
		machines("PRs", f.PRs, func(v PR) string { return v.Machine }),
		machines("SkeinActions", f.SkeinActions, func(v SkeinAction) string { return v.Machine }),
		machines("Received", f.Received, func(v Received) string { return v.Machine }),
		machines("Backgrounds", f.Backgrounds, func(v Background) string { return v.Machine }),
		machines("Starts", f.Starts, func(v Start) string { return v.Machine }),
		machines("RunNows", f.RunNows, func(v RunNow) string { return v.Machine }),
		machines("JobTakes", f.JobTakes, func(v JobTake) string { return v.Machine }),
		machines("ForgeCalls", f.ForgeCalls, func(v ForgeCall) string { return v.Machine }),
		machines("Steps", f.Steps, func(v Step) string { return v.Machine }),
		machines("Artifacts", f.Artifacts, func(v Artifact) string { return v.Machine }),
		machines("Proofs", f.Proofs, func(v Proof) string { return v.Machine }),
		machines("Decisions", f.Decisions, func(v Decision) string { return v.Machine }),
		machines("Links", f.Links, func(v Link) string { return v.Machine }),
		machines("CostLines", f.CostLines, func(v CostLine) string { return v.Machine }),
	)
}

// machines is nil when every fact in s names a machine, and otherwise names
// the slice and the first fact that names none.
func machines[T any](slice string, s []T, machine func(T) string) error {
	for i, v := range s {
		if strings.TrimSpace(machine(v)) == "" {
			return fmt.Errorf("%s[%d] names no machine", slice, i)
		}
	}
	return nil
}

// Facts that hold only the machine every fact carries. Nothing builds one.
type (
	// A Step is one step of a ticket's work.
	Step struct {
		Machine string `json:",omitempty"`
	}
	// An Artifact is a file or build a session made.
	Artifact struct {
		Machine string `json:",omitempty"`
	}
	// A Proof is a gate's verdict on a tree.
	Proof struct {
		Machine string `json:",omitempty"`
	}
	// A Decision is a ruling a session acted on.
	Decision struct {
		Machine string `json:",omitempty"`
	}
	// A Link joins two facts: a commit to its ticket, a call to its step.
	Link struct {
		Machine string `json:",omitempty"`
	}
	// A CostLine is one line of what a session spent.
	CostLine struct {
		Machine string `json:",omitempty"`
	}
)

// Session kinds.
const (
	Main     = "main"
	Subagent = "subagent"
)

// A Session is one Claude session: a sessionId, or a subagent's agentId under
// its Parent. A later fact of the same session fills what an earlier one
// left empty; StartedAt keeps the earliest.
type Session struct {
	Machine          string `json:",omitempty"` // the machine that observed it
	ID, Kind, Parent string
	Project, Agent   string // the roster's path and name; "" when it is not skein's
	StartedAt        time.Time
	EndedAt          time.Time // zero while it runs
	End              string    // stood_down, closed, killed, crashed; "" unknown
	Exit             *int
}

// A Total is Claude's own count for a session and model, from its cost-state
// line: the newest wins.
type Total struct {
	Machine                                                           string `json:",omitempty"` // the machine that observed it
	Session, Model                                                    string
	In, Out, Thinking, CacheRead, CacheWrite, WebSearches             int64
	CostUSD                                                           *float64
	LinesAdded, LinesRemoved, APIMillis, APIMillisNoRetry, ToolMillis *int64
	At                                                                time.Time
	Offset                                                            int64
}

// A Prompt is what set a turn going; Origin is Claude's turnOrigin, verbatim.
type Prompt struct {
	Machine                             string `json:",omitempty"` // the machine that observed it
	ID, Session, Origin, PermissionMode string
	FromAction                          string // the SendMessage that delivered it, if one did
	At                                  time.Time
	Offset                              int64
}

// A Call is one API call, counted once however many lines Claude wrote for it.
type Call struct {
	Machine                                string `json:",omitempty"` // the machine that observed it
	ID, Session, Prompt                    string
	Seq                                    int64 // its order in its session
	At                                     time.Time
	Model, RequestedModel, Effort          string
	ServiceTier, Speed, Branch, StopReason string
	// Endpoint is where the call was served, as the transcript names it
	// (message.usage.inference_geo, a region such as "global"), and none
	// where it names none: never a default host, since skein does not
	// guess an endpoint the runtime did not say (7.8).
	Endpoint                      string
	Sidechain                     bool
	Duration                      *time.Duration
	In, Out, Thinking, CacheRead  int64
	Cache5m, Cache1h, WebSearches int64
	Offset                        int64
}

// An Action is one tool call. A later fact of the same action fills its end:
// OK, EndedAt, ResultOffset, ResultBytes and Spawned.
type Action struct {
	Machine           string `json:",omitempty"` // the machine that observed it
	ID, Call, Session string
	At                time.Time
	Tool, MCPServer   string
	Target            string // through redact, at most 120 bytes
	TargetSum         []byte // sha256 of the whole normalised input
	Async             bool
	Task              string
	OK                *bool
	EndedAt           time.Time
	ResultOffset      *int64
	ResultBytes       *int64
	Spawned           string // the subagent session an Agent call started
	Offset            int64
}

// A Message is a SendMessage between sessions, keyed by its action. Its
// send writes ToName, Summary, TextSum and LineBytes, and its result MsgID and
// OK: a later fact fills what an earlier one left empty.
type Message struct {
	Machine     string `json:",omitempty"` // the machine that observed it
	Action, To  string
	DeliveredAt time.Time
	Bytes       int64
	ToName      string // the to its sender wrote, through redact
	Summary     string // the sender's own label, through redact
	TextSum     string // its text's key: the text is read from its action's line again
	MsgID       string
	OK          *bool
	LineBytes   int64 // its action's line's length, 0 unknown
}

// Received is a message another session sent, one per message its line
// holds, at Seq among them.
type Received struct {
	Machine                       string `json:",omitempty"` // the machine that observed it
	Session, From, TextSum, MsgID string // From through redact
	Seq                           int
	At                            time.Time
	LineBytes                     int64 // its line's length: with Offset, where its text is
	Offset                        int64
}

// A Background is work a tool call left running, or a subagent it ran, in
// the state the newest line gives it: a later fact of the same Action
// replaces an earlier one's state. Offset is the line that started it,
// whichever line said the state.
type Background struct {
	Machine               string `json:",omitempty"` // the machine that observed it
	Action, Session, Kind string
	What                  string // through redact, at most 120 bytes
	Status, Task          string
	At, EndedAt           time.Time
	Tokens                *int64
	Async                 bool
	Offset                int64
}

// A Start is a file's first timed line, or the first after a quiet gap: a
// session start or a resume.
type Start struct {
	Machine string `json:",omitempty"` // the machine that observed it
	At      time.Time
	Offset  int64
}

// An Event is one hook event from the spool: its kind, and Detail, what
// the kind leaves open (an attention's why). Fields are the event's other
// named values.
type Event struct {
	Machine                               string `json:",omitempty"` // the machine that observed it
	Session, Project, Agent, Kind, Detail string
	At                                    time.Time
	Offset                                int64
	Fields                                map[string]string
}

// A ForgeCall is one call an agent made of the forge's program through
// skein's shim (#3586): which API it reached, spec.ForgeREST or
// spec.ForgeGraphQL, and whether it wrote.
type ForgeCall struct {
	Machine             string `json:",omitempty"` // the machine that observed it
	Project, Agent, API string
	Write               bool
	At                  time.Time
	Offset              int64
}

// A Compaction is Claude's compact_boundary line.
type Compaction struct {
	Machine                        string `json:",omitempty"` // the machine that observed it
	Session, Trigger               string
	At                             time.Time
	PreTokens, PostTokens, Dropped *int64
	Offset                         int64
}

// Failure kinds.
const (
	APIError   = "api_error"
	RateLimit  = "rate_limit"
	Overloaded = "overloaded"
	Refused    = "refused"
)

// A Failure is spend that bought nothing: an API error line, never a call.
type Failure struct {
	Machine               string `json:",omitempty"` // the machine that observed it
	Session, Kind, Detail string
	At                    time.Time
	Offset                int64
}

// Work hows, by precedence.
const (
	Dispatch = "dispatch"
	PRLink   = "pr-link"
	Branch   = "branch"
	NowLine  = "now-line"
)

// Work is a session taking up a ticket, 'owner/repo#123', from At, said by How.
type Work struct {
	Machine              string `json:",omitempty"` // the machine that observed it
	Session, How, Ticket string
	At                   time.Time
	Offset               int64
}

// An Outcome is how a ticket's work ended.
type Outcome struct {
	Machine           string `json:",omitempty"` // the machine that observed it
	Ticket, Kind, Ref string
	At                time.Time
	Offset            int64
}

// A RunNow is one version of an agent's NOW line in a run log, at the
// time the commit that wrote it landed: Ticket the one it names, "" for
// none. Offset is a digest of its text, so a line edited in place is
// another line and the one before it stays.
type RunNow struct {
	Machine                string `json:",omitempty"` // the machine that observed it
	Project, Agent, Ticket string
	At                     time.Time
	Offset                 int64
}

// A Commit is one commit the work produced.
type Commit struct {
	Machine               string `json:",omitempty"` // the machine that observed it
	Ref, Ticket, Session  string
	At                    time.Time
	Files, Added, Removed int64
	Offset                int64
}

// A PR is one pull request opened, from Claude's pr-link line.
type PR struct {
	Machine         string `json:",omitempty"` // the machine that observed it
	Repo            string
	Number          int64
	Ticket, Session string
	At              time.Time
	Offset          int64
}

// A SkeinAction is one line of skein's own ledger.
type SkeinAction struct {
	Machine                                    string `json:",omitempty"` // the machine that observed it
	Project, Agent, Action, Reason, By, Config string
	Exit                                       *int
	At                                         time.Time
	Offset                                     int64
}

// A JobTake is one hold of a machine job's slot, from the ledger.
type JobTake struct {
	Machine                   string `json:",omitempty"` // the machine that observed it
	Project, By, Job, Command string
	StartedAt, EndedAt        time.Time
	WaitedS                   int64
	Offset                    int64
}
