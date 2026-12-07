package ledger

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/lines"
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

// Lines is every line of the file for project, oldest first. A line that
// does not parse is skipped and counted in bad: the log is skein's, and a
// torn last line from a crash must not hide the rest. A line past MaxLine
// is passed over and counted in bad too, and the read goes on past it.
func (File) Lines(d paths.Dirs, project string) (out []Line, bad int, err error) {
	p, err := Path(d)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(p) //nolint:gosec // skein's own state file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	all, bad, err := parse(p, f, st)
	for _, l := range all {
		if project == "" || l.Project == project {
			out = append(out, l)
		}
	}
	return out, bad, err
}

// parsed is the last whole parse of a log, kept while the file is the same
// one at the same size and time: a fleet's log had grown to 27 MB, and one
// read of what runs parsed it three times, 9 s of a send on a loaded Mac
// (#3862). An append changes the size, and a replaced log is another file.
var parsed struct { //nolint:gochecknoglobals // one parse a process, shared by every read of it
	sync.Mutex
	path  string
	info  os.FileInfo
	lines []Line
	bad   int
}

// parse is every readable line of the log f, at path p and as st found it,
// and how many were not: the last parse when nothing has changed since.
// Read hands out its own slice of them, never this one.
func parse(p string, f *os.File, st os.FileInfo) ([]Line, int, error) {
	parsed.Lock()
	defer parsed.Unlock()
	if was := parsed.info; was != nil && parsed.path == p && os.SameFile(was, st) && was.Size() == st.Size() && was.ModTime().Equal(st.ModTime()) {
		return parsed.lines, parsed.bad, nil
	}
	var all []Line
	bad := 0
	next, skipped, err := lines.From(io.NewSectionReader(f, 0, st.Size()), 0, MaxLine, func(b []byte, _ int64) {
		var l Line
		if json.Unmarshal(b, &l) != nil || !Readable(l.Schema) {
			bad++
			return
		}
		all = append(all, l)
	})
	bad += skipped
	if next < st.Size() {
		bad++ // a torn last line
	}
	if err == nil {
		parsed.path, parsed.info, parsed.lines, parsed.bad = p, st, all, bad
	}
	return all, bad, err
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
