package contract

// The state table's rules another domain asks through, and the values they
// take and give: the Orchestrator's plan and view name these, and
// internal/domain/state answers them, wired in cmd/skein, so neither imports
// the table.

import "time"

// A HookReading is the last hook event a session's runtime sent: which
// session, its kind and detail, when, and whether a tool's end followed it
// (the index's names).
type HookReading struct {
	Session, Kind, Detail string
	At                    time.Time
	ToolAfter             bool
}

// A Derived is a state and, for Unknown, what could not be read.
type Derived struct {
	State State
	Why   string
	// Note is what the runtime adds to a known state: why a session waits
	// (the list's waitingFor), or parked, a background session whose
	// process the supervisor stopped and whose conversation it keeps.
	Note string
	// Source is the runtime's reader that said a session's state: the hook
	// events, spec.SourceList or spec.SourceRecord. "" where no session
	// spoke: the ledger's word, a hold, or Unknown.
	Source string
}

// A Holder is a live process that has a session's id, by the record Claude
// wrote for it: a second one is a hand-run `claude --resume` of a
// conversation another process appends to.
type Holder struct {
	PID int
	// Started is when the process began (the record's startedAt), zero where
	// the record does not say.
	Started time.Time
}

// Rules are the state table's answers another domain asks for:
// internal/domain/state's Rules, or FakeRules in a test.
type Rules interface {
	// Past is the state an agent's last hook event at or before a past
	// moment says it was in then, and false where it says nothing.
	Past(h *HookReading) (Derived, bool)
	// Outside is the note on a session that processes other than own hold,
	// "" where none does.
	Outside(hs []Holder, own int) string
	// Others are the holders of hs that are not pid; ownGone says pid's
	// process is gone, so one holder left is another's.
	Others(hs []Holder, pid int, ownGone bool) []Holder
}

var _ Rules = FakeRules{}

// FakeRules answers what it is set to.
type FakeRules struct {
	Said    Derived
	Says    bool
	Note    string
	Holders []Holder
}

// Past is f's Said and Says, whatever h.
func (f FakeRules) Past(*HookReading) (Derived, bool) { return f.Said, f.Says }

// Outside is f's Note.
func (f FakeRules) Outside([]Holder, int) string { return f.Note }

// Others is f's Holders.
func (f FakeRules) Others([]Holder, int, bool) []Holder { return f.Holders }
