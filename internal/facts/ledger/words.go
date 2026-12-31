package ledger

import (
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The actions a line records. The morning report reads them.
const (
	Started      = spec.LedgerStarted
	Resumed      = spec.LedgerResumed
	Queued       = spec.LedgerQueued  // refused start, held in the queue with its reason
	Refused      = spec.LedgerRefused // refused start, not queued: unread, or a person asked once
	Expired      = spec.LedgerExpired // a throwaway's --wait ran out
	Requested    = "standdown requested"
	RefusedStop  = "refused stop"
	Closed       = spec.LedgerClosed
	Relinked     = spec.LedgerRelinked // seen linked to Remote Control again after its home's account moved
	Unlinked     = spec.LedgerUnlinked // a try to link it after which no link was seen, its reason why
	Parked       = spec.LedgerParked   // closed at its prompt with no stand-down: its next start resumes it
	Watch        = spec.LedgerWatch    // a watch round's trigger
	FailedAction = spec.LedgerFailed
	Adopted      = spec.LedgerAdopted    // a session skein did not start, bound to an agent: its next start resumes it
	Sent         = spec.LedgerSent       // a note posted to an agent's inbox by skein agent send: a watch round wakes it
	WithYou      = spec.LedgerWithYou    // a park, stop or note held because the operator focused on the agent, or a held note's release
	NoteLeft     = spec.LedgerNoteLeft   // a note posted to an agent skein did not wake, with why: it waits in the inbox for the agent's next start
	Dropped      = spec.LedgerDropped    // a held note taken out of an agent's inbox unread: withdrawn, replaced, expired or its ticket changed
	LastLinks    = "last answer"         // the links in a session's last answer, written just before its close
	Cloned       = spec.LedgerCloned     // a repo's main clone made before the first start that needs it
	Worktree     = spec.LedgerWorktree   // an agent's folder made before its start, the plan's line its reason
	Included     = spec.LedgerIncluded   // the ignored files copied into an agent's folder before its start
	Armed        = spec.LedgerArmed      // a main clone armed with its repo's hooks from origin's default branch
	Blocked      = spec.LedgerBlocked    // refused start: its folder is a path skein does not own, or its clone is not one
	OutOfChain   = spec.LedgerOutOfChain // a note delivered between agents of no chain or lane, counted and warned on, never refused (G-522)
	// FastForwarded is the roster's clone moved to its origin's default
	// branch by the watch, the commits it applied its reason.
	FastForwarded = "fast-forwarded"
	// BareRepaired is a fleet clone with a work tree whose core.bare a
	// repo's own hook or test wrote true, set back to false by the round,
	// the clone its reason.
	BareRepaired = "bare-repaired"
	// Gap is the Engine's line for what its record is missing: the time it
	// was down (DownReason), or what was written since the backup it
	// restored a database from.
	Gap = "gap"
	// Swept is the Engine's line for one detail table's sweep: its
	// cut-off, the rows it deleted, those kept for a session with no total
	// yet, and the config that set the rule (SweptLine).
	Swept = spec.LedgerSwept
	// Compacted is the Engine's line for a compaction of a database's file
	// after a sweep: its bytes before and after, or why it did not run or
	// failed, the file then as it was (CompactedLine).
	Compacted = spec.LedgerCompacted
	// Exported is the Engine's line for an export of a fleet's database: its
	// tables, rows and folder, or what failed (ExportedLine).
	Exported = "exported"
	// Rested is the Engine's line for a stop of its own, nothing having
	// needed it for the grace its reason names (RestedLine).
	Rested = spec.LedgerRested
	// Missed is the audit's line for an event the Engine was never told of,
	// the agent's it was, its kind the reason's.
	Missed = spec.LedgerMissed
	// WriteGranted is skein-database's line for a process it lets write.
	WriteGranted = spec.LedgerWriteGranted
)

// KindOK is the check an action must pass before Append writes its line:
// skein's own kinds and namespaced ones (acme.reconciled). The wiring fills
// it with domain/words' KindOK, since this package sits below domain and
// cannot import it. nil checks nothing.
var KindOK func(kind string) bool

// ErrKind is an action KindOK refuses.
var ErrKind = errors.New("an action that is neither one of skein's kinds nor namespaced (acme.reconciled)")

// CheckKind is ErrKind, naming action, where KindOK is set and refuses it.
func CheckKind(action string) error {
	if KindOK != nil && !KindOK(action) {
		return fmt.Errorf("%q: %w", action, ErrKind)
	}
	return nil
}
