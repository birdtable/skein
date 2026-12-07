package cmd

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A live is a session that runs now, as the runtime's own list and the
// process table read it.
type live struct {
	Session, ProcStart string
	PID                int
	State              contract.State
	// Status is the state as the runtime wrote it, for a state skein's own
	// reading leaves unknown.
	Status string
}

// liveOf is name's session that runs now, tied to it by its binding or its
// start, never by its folder alone: the session recorded, the binding's or
// the id skein minted, or a session in the binding's own process (its pid,
// started when the binding says, as a binding matches a record), resumed
// there by hand. n is how many run so; more than one is said, never guessed
// between. folder are the sessions that run in name's folder dir tied to it
// by nothing else, a person's or another's, which a stop names and never
// asks or closes through (the folder fallback once took a
// person's session).
func liveOf(d paths.Dirs, f *formation.Formation, reads []spec.SessionRead, name, dir, recorded string) (l live, n int, folder []live) {
	b, berr := bound.Read(d, f.Project, name)
	for _, rd := range reads {
		r := rd.Record
		alive := observe.Alive(rd, liveness)
		if rd.Err != nil || alive != spec.Yes || r.SessionID == "" {
			continue
		}
		got := live{Session: r.SessionID, ProcStart: r.ProcStart, PID: r.PID, State: observe.Session(rd, alive).State, Status: r.Status}
		tied := r.SessionID == recorded || (berr == nil && b.SessionID != "" && r.SessionID == b.SessionID) || (berr == nil && sameProcess(b, r))
		switch {
		case tied:
			n++
			l = got
		case dir != "" && r.Cwd != "" && state.Within(r.Cwd, dir):
			folder = append(folder, got)
		}
	}
	if n != 1 {
		return live{}, n, folder
	}
	return l, 1, folder
}

// sameProcess is whether the binding's process is r's: the same pid,
// started at the same time, so a pid the system gave another process since
// is not read as the agent's (as a binding matches a record).
func sameProcess(b bound.Binding, r spec.Session) bool {
	return b.PID != nil && *b.PID == r.PID && r.PID > 0 && b.PIDStart != "" &&
		spec.SameProcStart(b.PIDStart, r.ProcStart)
}

// resumedOutside is the line naming a live session that is not the one
// skein recorded for name.
func resumedOutside(name string, l live, recorded string) string {
	return fmt.Sprintf("%s runs session %s (pid %d), not the recorded %s: it was resumed outside skein", name, short8(l.Session), l.PID, short8(recorded))
}

// notAsked is the line naming a session in name's folder that nothing ties
// to name: it is not asked, and nothing is closed through it.
func notAsked(name string, l live) string {
	return fmt.Sprintf("a session runs in %s's folder that skein did not start: %s (pid %d); it is not asked", name, short8(l.Session), l.PID)
}

// rebind makes name's binding the live session l, so its next start
// resumes the conversation that ran, and status and the plan read the
// session that runs: l's id, its process and when that started.
// The binding's folder is kept.
func rebind(d paths.Dirs, f *formation.Formation, name string, l live, now time.Time) error {
	b, err := bound.Read(d, f.Project, name)
	if err != nil {
		return err
	}
	pid := l.PID
	b.SessionID, b.PID, b.PIDStart, b.Transcript, b.Source, b.At = l.Session, &pid, l.ProcStart, "", SourceObserved, now.UTC()
	return bound.Write(d, b)
}

// SourceObserved is a binding skein moved to the session it found running
// in the agent's process, resumed outside skein.
const SourceObserved = "observed"

// short8 is a session id as the plan shows it: its first eight.
func short8(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// askedSession is the session a stand-down of name asks, and its process,
// 0 where none was read: the one that runs now tied to name by its binding
// or its start (liveOf), which a hand resume may have made another than
// recorded. recorded is the binding's session or the id skein
// minted, never one matched by folder alone. A mismatch is said; the
// record moves to the live one only once the stop is accepted (closeStopped).
// A session in the folder tied by nothing is named, never asked; two
// running tied are said, and the recorded one asked.
func askedSession(fl *crew, name, dir, recorded string) (string, int) {
	l, n, folder := liveOf(fl.Dirs, fl.Roster, fl.Reads, name, dir, recorded)
	for _, o := range folder {
		con.Info("%s", con.Attn(notAsked(name, o)))
	}
	switch {
	case n == 1 && recorded != "" && l.Session != recorded:
		con.Info("%s", con.Attn(resumedOutside(name, l, recorded)+": the stand-down asks "+short8(l.Session)+", and its record names it once the stop is accepted"))
		return l.Session, l.PID
	case n == 1:
		return l.Session, l.PID
	case n > 1:
		con.Info("%s", con.Attn(fmt.Sprintf("%d sessions of %s run: the stand-down asks the recorded %s", n, name, short8(recorded))))
	}
	return recorded, 0
}

// rebindIfMoved moves name's binding to session, the one its stand-down
// asked, when that is not the binding's and it runs, read in fl: a stop's
// close, accepted, of a session resumed outside skein. Nothing is
// moved for a refused stop.
func rebindIfMoved(fl *crew, name, session string) {
	b, err := bound.Read(fl.Dirs, fl.Roster.Project, name)
	if err != nil || session == "" || b.SessionID == session {
		return
	}
	l, n, _ := liveOf(fl.Dirs, fl.Roster, fl.Reads, name, "", session)
	if n != 1 || l.Session != session {
		return
	}
	if err := rebind(fl.Dirs, fl.Roster, name, l, fleetNow()); err != nil {
		ui.Warn("%s's record could not be moved to session %s: %v", name, short8(session), err)
		return
	}
	con.Info("%s", con.Note(fmt.Sprintf("%s's record names session %s now, the one that ran", name, short8(session))))
}
