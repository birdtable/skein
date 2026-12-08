package ledger

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Read is every line of the wired Book for project, oldest first.
func Read(d paths.Dirs, project string) (out []Line, bad int, err error) {
	b, err := book()
	if err != nil {
		return nil, 0, err
	}
	return b.Lines(d, project)
}

// QueuedSince is when each agent of project first queued in its current
// wait: its first queued line after its last start, or nothing for an
// agent not waiting.
func QueuedSince(lines []Line) map[string]time.Time {
	since := map[string]time.Time{}
	for _, l := range lines {
		switch l.Action {
		case Queued:
			if _, ok := since[l.Agent]; !ok {
				since[l.Agent] = l.At
			}
		case Started, Resumed, Expired:
			delete(since, l.Agent)
		}
	}
	return since
}

// Holding is the hold on agent the log says still stands: its last queue
// line that no start, resume or expiry followed, and false when none does.
// It is what the guards said at the last plan; a plan since that found
// room logged the start.
func Holding(lines []Line, agent string) (Line, bool) {
	var held Line
	ok := false
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Queued:
			held, ok = l, true
		case Started, Resumed, Adopted, Expired:
			ok = false
		}
	}
	return held, ok
}

// FreshAsked is whether the hold on agent that stands is a start asked
// for with --fresh: a queue line since its last start, resume, adoption or
// expiry that says so. Each plan's queue line after it repeats the
// hold, and keeps it.
func FreshAsked(lines []Line, agent string) bool {
	fresh := false
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Queued:
			fresh = fresh || l.Fresh
		case Started, Resumed, Adopted, Expired:
			fresh = false
		}
	}
	return fresh
}

// AccountAsked is the account the hold on agent that stands was asked to
// run on with --account, "" when it was not: read as FreshAsked is.
func AccountAsked(lines []Line, agent string) string {
	acct := ""
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Queued:
			if l.Account != "" {
				acct = l.Account
			}
		case Started, Resumed, Adopted, Expired:
			acct = ""
		}
	}
	return acct
}

// HeldSince is when the hold Holding names began: the first queue line
// since agent's last start, resume, adoption or expiry, which each plan's
// queue line after it only repeats. False when no hold stands.
func HeldSince(lines []Line, agent string) (time.Time, bool) {
	var since time.Time
	ok := false
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Queued:
			if !ok {
				since, ok = l.At, true
			}
		case Started, Resumed, Adopted, Expired:
			ok = false
		}
	}
	return since, ok
}

// ClosedSince is whether agent's last line in the log is a close: its pane
// was closed after its process exited, and nothing has started, resumed or
// adopted it since. A guard's decision is passed over: it records an answer
// to the agent, not what became of its run.
func ClosedSince(lines []Line, agent string) bool {
	closed := false
	for _, l := range lines {
		if l.Agent == agent && l.Action != spec.LedgerDecision {
			closed = l.Action == Closed
		}
	}
	return closed
}

// LastRan is when agent's last line in the log is a start, a resume or an
// adoption, and zero when its last line is anything else or it has none: a
// run that no line of skein's ended. A guard's decision is passed over.
func LastRan(lines []Line, agent string) time.Time {
	var at time.Time
	for _, l := range lines {
		if l.Agent != agent || l.Action == spec.LedgerDecision {
			continue
		}
		switch l.Action {
		case Started, Resumed, Adopted:
			at = l.At
		default:
			at = time.Time{}
		}
	}
	return at
}

// Unended is when each of agent's last runs began, back to the last one a
// line of skein's ended: a close, a park, a stand-down asked or an expiry.
// Each went down by itself, a crash or an exit, but the last, which may
// still run. nil when skein ended the last run. Oldest first.
func Unended(lines []Line, agent string) []time.Time {
	var out []time.Time
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Started, Resumed, Adopted:
			out = append(out, l.At)
		case Closed, Parked, Requested, Expired:
			out = nil
		}
	}
	return out
}

// Ended is what the log says of agent's last session, for an agent no live
// session record speaks for: ran is No when the log holds no start of it,
// and clean is Yes when its last start was followed by a close, No when
// nothing closed it. A session that ended with nothing logged, a launcher's
// server gone, a reboot or a kill, is so stopped unexpectedly, and the
// reconcile resumes its conversation; read as unknown, every agent of a
// rebooted machine started fresh and lost its conversation. An
// adoption counts as a start: the adopted session is the conversation the
// agent's first start resumes, and read as never started it began
// fresh. A park is a close: skein closed it at its prompt.
func Ended(lines []Line, agent string) (ran, clean spec.Tri) {
	ran, clean = spec.No, spec.Unread
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Started, Resumed, Adopted:
			ran, clean = spec.Yes, spec.No
		case Closed, Parked:
			if ran == spec.Yes {
				clean = spec.Yes
			}
		}
	}
	return ran, clean
}

// Ending is how agent's last run ended, read from what happened since its
// last start, resume or adoption. asked is whether skein asked it to stand
// down or parked it (a person's stop, an idle stand-down, a make-room one,
// a park): its worktree and conversation were kept, so it is parked, not
// finished. finished is a close of a dead pane whose process had exited 0
// with no such ask: the agent ended itself. A close that found a status
// other than 0, or none read, is a crash looked at late, and neither is
// true of it.
func Ending(lines []Line, agent string) (asked, finished bool) {
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Started, Resumed, Adopted:
			asked, finished = false, false
		case Requested, Parked:
			asked = true
		case Closed:
			if l.Exit != nil && *l.Exit == 0 {
				finished = true
			}
		}
	}
	return asked, finished && !asked
}
