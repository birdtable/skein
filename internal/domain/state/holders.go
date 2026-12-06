package state

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Holder is a live process that has a session's id, by the record Claude
// wrote for it: a second one is a hand-run `claude --resume` of a
// conversation another process appends to.
type Holder struct {
	PID int
	// Started is when the process began (the record's startedAt), zero where
	// the record does not say.
	Started time.Time
}

// Holders are the live processes among reads whose record names sessionID,
// in pid order: HoldersRead without what it could not read.
func Holders(reads []spec.SessionRead, sessionID string, alive spec.Liveness) []Holder {
	hs, _ := HoldersRead(reads, sessionID, alive)
	return hs
}

// HoldersRead is Holders, and what could not be read of the session's own
// records, one line each: a record that parsed as its own and cannot be used, and a
// pid whose record cannot be told from a later process's, since unread is
// never no, and a pid not known to hold is not said to. A record that
// names no session, or another, is not the session's and is not said. ""
// names no session and has no holders. alive checks each pid by its start
// time, so a record its process outlived is not one.
func HoldersRead(reads []spec.SessionRead, sessionID string, alive spec.Liveness) ([]Holder, []string) {
	if sessionID == "" {
		return nil, nil
	}
	var out []Holder
	var unread []string
	add := func(r spec.Session) {
		if r.SessionID != sessionID || r.PID <= 0 {
			return
		}
		switch alive(r.PID, r.ProcStart) {
		case spec.No:
			return
		case spec.Unread:
			unread = append(unread, fmt.Sprintf("whether pid %d is still the process that wrote its record of session %s", r.PID, sessionID))
			return
		}
		if slices.ContainsFunc(out, func(h Holder) bool { return h.PID == r.PID }) {
			return
		}
		h := Holder{PID: r.PID}
		if ms := r.StartedAt; ms > 0 {
			h.Started = time.UnixMilli(ms)
		}
		out = append(out, h)
	}
	seen := map[string]bool{}
	for _, rd := range reads {
		// two homes whose sessions/ link to one folder show a record twice:
		// it is read once, by its real path
		if rd.Path != "" {
			at, err := filepath.EvalSymlinks(rd.Path)
			if err != nil {
				at = rd.Path
			}
			if seen[at] {
				continue
			}
			seen[at] = true
		}
		if rd.Err != nil {
			if rd.Record.SessionID == sessionID {
				unread = append(unread, fmt.Sprintf("%s: %v", filepath.Base(rd.Path), rd.Err))
			}
			continue
		}
		add(rd.Record)
		for _, r := range rd.Procs {
			add(r)
		}
	}
	slices.SortFunc(out, func(a, b Holder) int { return a.PID - b.PID })
	return out, unread
}

// Others are hs without the process pid: an agent's own. With no pid
// known (an agent whose SessionStart never bound one) a lone holder may be
// the agent itself, so none is another's; two are. A caller that knows the
// agent's own process is gone says so with ownGone, and every holder is
// another's.
func Others(hs []Holder, pid int, ownGone bool) []Holder {
	if pid <= 0 && !ownGone && len(hs) < 2 {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(hs), func(h Holder) bool { return h.PID == pid })
}

// Several is the note on a session more than one process holds, "session
// held by 2 processes: pids 41, 52", and "" for one or none.
func Several(hs []Holder) string {
	if len(hs) < 2 {
		return ""
	}
	pids := make([]string, len(hs))
	for i, h := range hs {
		pids[i] = fmt.Sprint(h.PID)
	}
	return fmt.Sprintf("session held by %d processes: pids %s", len(hs), strings.Join(pids, ", "))
}

// Outside is the note on a session held by a process beside the agent's own
// (own, the pid its binding names): "its session is also held by pid 52,
// since 07:08Z, a process skein did not bind to it". It says nothing where
// the agent's own process is not among the holders, since the agent is then
// down and the holder is the one that waits it out, and nothing
// where no other holds the session. With no own pid known it cannot say which
// is which, and says Several's count instead.
func Outside(hs []Holder, own int) string {
	if own <= 0 {
		return Several(hs)
	}
	if !slices.ContainsFunc(hs, func(h Holder) bool { return h.PID == own }) {
		return ""
	}
	others := Others(hs, own, false)
	if len(others) == 0 {
		return ""
	}
	parts := make([]string, len(others))
	for i, h := range others {
		parts[i] = fmt.Sprintf("pid %d", h.PID)
		if !h.Started.IsZero() {
			parts[i] += ", since " + clock.HM(h.Started)
		}
	}
	tail := ", a process skein did not bind to it"
	if len(others) > 1 {
		tail = ", processes skein did not bind to it"
	}
	return "its session is also held by " + strings.Join(parts, "; ") + tail
}

// Running are the live processes that are agent name's session now, whoever
// started them, read again as a start launches, in pid order:
// each whose record or command line holds session (the id the start resumes,
// or the agent's last), and each whose record names name in its folder dir.
// A command line says no folder, so a name there alone is not matched:
// another project's agent may share it. What could not be read is said, one
// line each, as HoldersRead says it, never none.
func Running(reads []spec.SessionRead, claims []spec.Session, name, dir, session string, alive spec.Liveness) ([]Holder, []string) {
	out, unread := HoldersRead(reads, session, alive)
	add := func(h Holder) {
		if !slices.ContainsFunc(out, func(o Holder) bool { return o.PID == h.PID }) {
			out = append(out, h)
		}
	}
	for _, c := range claims {
		if session != "" && c.SessionID == session && c.PID > 0 {
			add(Holder{PID: c.PID})
		}
	}
	named := func(r spec.Session) {
		if name == "" || dir == "" || r.Name != name || r.PID <= 0 || !sameDir(r.Cwd, dir) {
			return
		}
		switch alive(r.PID, r.ProcStart) {
		case spec.No:
			return
		case spec.Unread:
			unread = append(unread, fmt.Sprintf("whether pid %d is still the process that wrote its record of %s", r.PID, name))
			return
		default:
			// it runs: the record's process holds the name
		}
		h := Holder{PID: r.PID}
		if r.StartedAt > 0 {
			h.Started = time.UnixMilli(r.StartedAt)
		}
		add(h)
	}
	for _, rd := range reads {
		if rd.Err != nil {
			continue
		}
		named(rd.Record)
		for _, r := range rd.Procs {
			named(r)
		}
	}
	slices.SortFunc(out, func(a, b Holder) int { return a.PID - b.PID })
	return out, unread
}

// sameDir is whether a and b are one folder, by their real paths where they
// can be read.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	resolved := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return filepath.Clean(a) == filepath.Clean(b) || resolved(a) == resolved(b)
}
