package ledger

import (
	"slices"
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

// ReadAfter is project's lines past the first after, and how many there
// are in all: the wired Book's own tail where it reads one, else Read's,
// cut.
func ReadAfter(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error) {
	b, err := book()
	if err != nil {
		return nil, 0, 0, err
	}
	if t, ok := b.(Tailer); ok {
		return t.LinesAfter(d, project, after)
	}
	lines, bad, err := b.Lines(d, project)
	if err != nil {
		return nil, 0, bad, err
	}
	if after < len(lines) {
		tail = lines[max(after, 0):]
	}
	return tail, len(lines), bad, nil
}

// ReadPick is Read's lines of pick alone, asked of the wired Book where it
// picks, so a reader of a few lines is not sent the whole chain; the lines
// are picked here too, whatever the Book or the Engine sent.
func ReadPick(d paths.Dirs, project string, pick spec.LedgerPick) (out []Line, bad int, err error) {
	b, err := book()
	if err != nil {
		return nil, 0, err
	}
	return readPick(b, d, project, pick)
}

// readPick is ReadPick of the Book b.
func readPick(b Book, d paths.Dirs, project string, pick spec.LedgerPick) (out []Line, bad int, err error) {
	var lines []Line
	if p, ok := b.(Picker); ok {
		lines, bad, err = p.LinesPick(d, project, pick)
	} else {
		lines, bad, err = b.Lines(d, project)
	}
	if err != nil {
		return nil, bad, err
	}
	for _, l := range lines {
		if !l.At.Before(pick.Since) && (len(pick.Actions) == 0 || slices.Contains(pick.Actions, l.Action)) {
			out = append(out, l)
		}
	}
	return out, bad, nil
}

// A Picker is a Book that asks for the lines of a pick alone.
type Picker interface {
	LinesPick(d paths.Dirs, project string, pick spec.LedgerPick) ([]Line, int, error)
}

// ReadPast is ReadAfter for a process that holds none of the chain: the
// wired Book's own ask past after where it has one (Paster), else
// ReadAfter's.
func ReadPast(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error) {
	b, err := book()
	if err != nil {
		return nil, 0, 0, err
	}
	if p, ok := b.(Paster); ok {
		return p.LinesPast(d, project, after)
	}
	return ReadAfter(d, project, after)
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

// Holding is the hold on agent the log says still stands (spec.LedgerHoldingAt).
func Holding(lines []Line, agent string) (Line, bool) {
	if i, ok := spec.LedgerHoldingAt(lines, agent); ok {
		return lines[i], true
	}
	return Line{}, false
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

// HeldSince is when the hold Holding names began (spec.LedgerHeldSince).
func HeldSince(lines []Line, agent string) (time.Time, bool) {
	return spec.LedgerHeldSince(lines, agent)
}

// aside is whether a line of action says nothing of what became of its
// agent's run: a guard's answer to it, a line about its notes, its budget's
// warning, a probe's failure told to it, or an event of its the Engine was
// not told of.
func aside(action string) bool {
	switch action {
	case spec.LedgerDecision, spec.LedgerBudgetWarned, spec.LedgerProbeFailed, spec.LedgerProbeUnread, Missed:
		return true
	}
	return spec.LedgerNotes(action)
}

// ClosedSince is whether agent's last line in the log is a close: its pane
// was closed after its process exited, and nothing has started, resumed or
// adopted it since. A line that says nothing of its run is passed over
// (aside).
func ClosedSince(lines []Line, agent string) bool {
	closed := false
	for _, l := range lines {
		if l.Agent == agent && !aside(l.Action) {
			closed = l.Action == Closed
		}
	}
	return closed
}

// LastRan is when agent's last line in the log is a start, a resume or an
// adoption, and zero when its last line is anything else or it has none: a
// run that no line of skein's ended. A line that says nothing of its run is
// passed over (aside).
func LastRan(lines []Line, agent string) time.Time {
	var at time.Time
	for _, l := range lines {
		if l.Agent != agent || aside(l.Action) || l.Action == Relinked {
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

// Ended is what the log says of agent's last session (spec.LedgerEnded).
func Ended(lines []Line, agent string) (ran, clean spec.Tri) {
	return spec.LedgerEnded(lines, agent)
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

// Runs is agent's LastRan and Unended in lines, the fields of the plan's
// own Runs, which converts it.
type Runs struct {
	Last     time.Time
	Unended  []time.Time
	Relinked string
}

// RunsOf is agent's Runs in lines.
func RunsOf(lines []Line, agent string) Runs {
	return Runs{Last: LastRan(lines, agent), Unended: Unended(lines, agent), Relinked: LastRelinked(lines, agent)}
}

// LastRelinked is the account agent's run last linked to Remote Control on
// again, from its last relinked line since its last start, resume or
// adoption: "" when none has been sent since.
func LastRelinked(lines []Line, agent string) string {
	on := ""
	for _, l := range lines {
		if l.Agent != agent {
			continue
		}
		switch l.Action {
		case Started, Resumed, Adopted:
			on = ""
		case Relinked:
			on = l.Account
		}
	}
	return on
}
