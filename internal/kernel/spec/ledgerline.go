package spec

import (
	"context"
	"fmt"
	"time"
)

// A LedgerLine is one line of a fleet's ledger as the Orchestrator writes
// it and the view reads it: facts/ledger's Line without its chain, which
// the ledger fills as it writes the line.
type LedgerLine struct {
	At      time.Time
	Project string
	Agent   string
	Action  string
	Reason  string
	// By is who asked: SKEIN_AGENT of the caller, or operator.
	By string
	// Config is the effective config's hash a start recorded.
	Config string
	// Session is the runtime's session a start ran or a resume picked up.
	Session string
	// Ticket is the issue a start's task named, owner/repo#123.
	Ticket string
	// Account is a queue line's --account, which the start that runs it
	// keeps; a start's or a resume's own, the account it ran on; and a
	// relinked or unlinked line's, the one the link was tried on.
	Account string
	// Fresh is a queue line for a start asked for with --fresh.
	Fresh bool
	// PastLimit is a start line for a start --past-limit let past a full
	// account.
	PastLimit bool
}

// LedgerAgent is the line's agent: with LedgerAction and LedgerAt, it
// makes a LedgerLine a LedgerRow.
func (l LedgerLine) LedgerAgent() string { return l.Agent }

// LedgerAction is the line's action.
func (l LedgerLine) LedgerAction() string { return l.Action }

// LedgerAt is when the line was written.
func (l LedgerLine) LedgerAt() time.Time { return l.At }

// A LedgerRow is a ledger line as the hold readers read it: facts/ledger's
// Line and LedgerLine both, so the one reading serves either.
type LedgerRow interface {
	LedgerAgent() string
	LedgerAction() string
	LedgerAt() time.Time
}

// LedgerRefusalMark marks a refused or blocked start's reason among an
// agent's last held reasons (plan.Deps.LastQueued, the ledger's
// LastQueued), so a refusal reads apart from a queue's reason of the same
// words, and a round that refuses for the reason the ledger last gave
// writes no line again.
const LedgerRefusalMark = "refused: "

// The actions a ledger line records that the Orchestrator writes or the
// view reads. facts/ledger names each by these.
const (
	LedgerStarted  = "started"
	LedgerResumed  = "resumed"
	LedgerQueued   = "queued"  // refused start, held in the queue with its reason
	LedgerRefused  = "refused" // refused start, not queued: unread, or a person asked once
	LedgerExpired  = "expired" // a throwaway's --wait ran out
	LedgerClosed   = "closed"
	LedgerParked   = "parked" // closed at its prompt with no stand-down: its next start resumes it
	LedgerWatch    = "watch"  // a watch round's trigger
	LedgerFailed   = "failed"
	LedgerAdopted  = "adopted"  // a session skein did not start, bound to an agent: its next start resumes it
	LedgerCloned   = "cloned"   // a repo's main clone made before the first start that needs it
	LedgerWorktree = "worktree" // an agent's folder made before its start, the plan's line its reason
	LedgerIncluded = "included" // the ignored files copied into an agent's folder before its start
	LedgerArmed    = "armed"    // a main clone armed with its repo's hooks from origin's default branch
	LedgerBlocked  = "blocked"  // refused start: its folder is a path skein does not own, or its clone is not one
	LedgerRelinked = "relinked" // a running session seen linked to Remote Control again after its home's account moved: Account is the one it links on
	LedgerUnlinked = "unlinked" // a try to link a running session to Remote Control again after which no link was seen: Account is the one tried, its reason why
	// LedgerSwept and LedgerCompacted are the Engine's keeping of a fleet's
	// database, a sweep and a compaction of its file: facts/ledger's Swept
	// and Compacted. No plan reads either.
	LedgerSwept     = "swept"
	LedgerCompacted = "compacted"
	// LedgerRested is the Engine's own stop, since nothing needed it:
	// facts/ledger's Rested. No plan reads it.
	LedgerRested = "rested"
	// LedgerJobTaken is one hold of a heavy job's slot, written as skein job
	// lets it go. It names no agent.
	LedgerJobTaken = "job taken"
	// LedgerMissed is an event the Engine was never told of, its agent's, as
	// the audit found it. No plan reads it.
	LedgerMissed = "event missed"
	// LedgerWriteGranted is skein-database letting a process write to a
	// database, once for that process.
	LedgerWriteGranted = "write granted"
)

// LedgerHoldingAt is where the hold on agent the log says still stands is:
// its last queue line that no start, resume, adoption or expiry followed,
// and false when none does. It is what the guards said at the last plan; a
// plan since that found room logged the start.
func LedgerHoldingAt[L LedgerRow](lines []L, agent string) (int, bool) {
	at, ok := 0, false
	for i, l := range lines {
		if l.LedgerAgent() != agent {
			continue
		}
		switch l.LedgerAction() {
		case LedgerQueued:
			at, ok = i, true
		case LedgerStarted, LedgerResumed, LedgerAdopted, LedgerExpired:
			ok = false
		}
	}
	return at, ok
}

// LedgerHeldSince is when the hold LedgerHoldingAt finds began: the first
// queue line since agent's last start, resume, adoption or expiry, which
// each plan's queue line after it only repeats. False when no hold stands.
func LedgerHeldSince[L LedgerRow](lines []L, agent string) (time.Time, bool) {
	var since time.Time
	ok := false
	for _, l := range lines {
		if l.LedgerAgent() != agent {
			continue
		}
		switch l.LedgerAction() {
		case LedgerQueued:
			if !ok {
				since, ok = l.LedgerAt(), true
			}
		case LedgerStarted, LedgerResumed, LedgerAdopted, LedgerExpired:
			ok = false
		}
	}
	return since, ok
}

// LedgerLastStart is when the log last started, resumed or adopted agent, the
// zero time where it never did.
func LedgerLastStart[L LedgerRow](lines []L, agent string) time.Time {
	var at time.Time
	for _, l := range lines {
		if l.LedgerAgent() != agent {
			continue
		}
		switch l.LedgerAction() {
		case LedgerStarted, LedgerResumed, LedgerAdopted:
			at = l.LedgerAt()
		}
	}
	return at
}

// LedgerEnded is what the log says of agent's last session, for an agent no
// live session record speaks for: ran is No when the log holds no start of
// it, and clean is Yes when its last start was followed by a close, No when
// nothing closed it. A session that ended with nothing logged, a launcher's
// server gone, a reboot or a kill, is so stopped unexpectedly, and the
// reconcile resumes its conversation; read as unknown, every agent of a
// rebooted machine started fresh and lost its conversation. An adoption
// counts as a start: the adopted session is the conversation the agent's
// first start resumes, and read as never started it began fresh. A park is
// a close: skein closed it at its prompt.
func LedgerEnded[L LedgerRow](lines []L, agent string) (ran, clean Tri) {
	ran, clean = No, Unread
	for _, l := range lines {
		if l.LedgerAgent() != agent {
			continue
		}
		switch l.LedgerAction() {
		case LedgerStarted, LedgerResumed, LedgerAdopted:
			ran, clean = Yes, No
		case LedgerClosed, LedgerParked:
			if ran == Yes {
				clean = Yes
			}
		}
	}
	return ran, clean
}

// LedgerLife is the actions the folds above read, LedgerHoldingAt,
// LedgerHeldSince, LedgerLastStart and LedgerEnded: over a ledger's lines of
// these alone each answers as over all of them. A reader of them asks for
// these (LedgerLinesPicked); a fold that reads another action adds it here.
func LedgerLife() []string {
	return []string{LedgerQueued, LedgerStarted, LedgerResumed, LedgerAdopted, LedgerExpired, LedgerClosed, LedgerParked}
}

// A LedgerBook writes and reads whole lines of a fleet's ledger: the
// Orchestrator's plan writes its starts and holds through it, and the plan's
// rounds and the view read the ledger through it, importing no facts/ledger.
type LedgerBook interface {
	// WriteLine appends l, the line of what was done, to the ledger of
	// l.Project, bounded by the ledger's own wait, as an act of ctx's step:
	// refused once the step was left, and never for ctx's end.
	WriteLine(ctx context.Context, l LedgerLine) error
	// LedgerLines is every line of project's ledger, oldest first, and how
	// many did not parse.
	LedgerLines(project string) ([]LedgerLine, int, error)
	// LedgerLinesPicked is LedgerLines of pick alone: a fleet's ledger grows
	// for as long as it runs, and a reader of a few actions is not sent the
	// rest.
	LedgerLinesPicked(project string, pick LedgerPick) ([]LedgerLine, int, error)
}

// A LedgerTail is a LedgerBook that reads project's lines past the first
// after, and how many there are in all, copying none before them: what a
// poll that holds after lines asks.
type LedgerTail interface { //nolint:iface // port: facts/ledger implements it and plan calls it, outside this package
	LedgerLinesAfter(project string, after int) (tail []LedgerLine, total, bad int, err error)
}

// A LedgerPast is a LedgerBook that reads project's lines past the first
// after alone, holding nothing and asking for no line before the after-th:
// what a process with nothing held of the chain asks to learn whether it
// moved past a place it was told. total is after and the lines past it
// where the after-th line is there, and 0 where the chain is shorter now.
type LedgerPast interface { //nolint:iface // port: facts/ledger implements it and plan calls it, outside this package
	LedgerLinesPast(project string, after int) (tail []LedgerLine, total, bad int, err error)
}

// WiredLedgerBook is the ledger under the state folder state that the build
// wired (RegisterLedger), as a LedgerBook, or ErrNotRegistered naming it.
func WiredLedgerBook(state string) (LedgerBook, error) {
	a, err := WiredLedger(state)
	if err != nil {
		return nil, err
	}
	b, ok := a.(LedgerBook)
	if !ok {
		return nil, fmt.Errorf("the ledger's book: %w", ErrNotRegistered)
	}
	return b, nil
}
