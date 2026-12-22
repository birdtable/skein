package state

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Holders are the live processes among reads whose record names sessionID,
// in pid order: HoldersRead without what it could not read.
func Holders(reads []spec.SessionRead, sessionID string, alive spec.Liveness) []contract.Holder {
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
func HoldersRead(reads []spec.SessionRead, sessionID string, alive spec.Liveness) ([]contract.Holder, []string) { //nolint:gocognit // its body is as it was: only the type it returns moved to the contract
	if sessionID == "" {
		return nil, nil
	}
	var out []contract.Holder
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
		if slices.ContainsFunc(out, func(h contract.Holder) bool { return h.PID == r.PID }) {
			return
		}
		h := contract.Holder{PID: r.PID}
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
	slices.SortFunc(out, func(a, b contract.Holder) int { return a.PID - b.PID })
	return out, unread
}

// A Seat is the agent Running looks for as it starts: its name, its folder,
// and the session the start resumes or it last had, "" for none.
type Seat struct{ Name, Dir, Session string }

// Running are the live processes that are s's session now, whoever
// started them, read again as a start launches, in pid order:
// each whose record or command line holds its session, and each whose record
// names it in its folder.
// A command line says no folder, so a name there alone is not matched:
// another project's agent may share it. What could not be read is said, one
// line each, as HoldersRead says it, never none: whether a folder that is its
// own in another spelling is its own, which same answers, is among it.
func Running(reads []spec.SessionRead, claims []spec.Session, s Seat, alive spec.Liveness, same spec.SameFolder) ([]contract.Holder, []string) {
	out, unread := HoldersRead(reads, s.Session, alive)
	add := func(h contract.Holder) {
		if !slices.ContainsFunc(out, func(o contract.Holder) bool { return o.PID == h.PID }) {
			out = append(out, h)
		}
	}
	for _, c := range claims {
		if s.Session != "" && c.SessionID == s.Session && c.PID > 0 {
			add(contract.Holder{PID: c.PID})
		}
	}
	for _, rd := range reads {
		if rd.Err != nil {
			continue
		}
		for _, r := range append([]spec.Session{rd.Record}, rd.Procs...) {
			switch runs, why := s.runs(r, alive, same); runs {
			case spec.Yes:
				h := contract.Holder{PID: r.PID}
				if r.StartedAt > 0 {
					h.Started = time.UnixMilli(r.StartedAt)
				}
				add(h)
			case spec.Unread:
				unread = append(unread, why)
			case spec.No: // another's, or gone
			}
		}
	}
	slices.SortFunc(out, func(a, b contract.Holder) int { return a.PID - b.PID })
	return out, unread
}

// runs is whether r is a live process that names s in its folder, and what
// could not be read where that is unread.
func (s Seat) runs(r spec.Session, alive spec.Liveness, same spec.SameFolder) (spec.Tri, string) {
	if s.Name == "" || r.Name != s.Name || r.PID <= 0 {
		return spec.No, ""
	}
	at := sameDir(r.Cwd, s.Dir, same)
	if at == spec.No {
		return spec.No, ""
	}
	switch alive(r.PID, r.ProcStart) {
	case spec.No:
		return spec.No, ""
	case spec.Unread:
		return spec.Unread, fmt.Sprintf("whether pid %d is still the process that wrote its record of %s", r.PID, s.Name)
	case spec.Yes: // it runs: the record's process holds the name
	}
	if at == spec.Unread {
		return spec.Unread, fmt.Sprintf("whether %s, where pid %d runs as %s, is its folder %s", r.Cwd, r.PID, s.Name, s.Dir)
	}
	return spec.Yes, ""
}

// sameDir is whether a and b are one folder, by their real paths where they
// can be read, and by same where they may be two spellings of one.
func sameDir(a, b string, same spec.SameFolder) spec.Tri {
	if a == "" || b == "" {
		return spec.No
	}
	resolved := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return spec.Yes
	}
	return oneFolder(resolved(a), resolved(b), same)
}
