package cmd

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A live is a session that runs now (statusread.Live).
type live = statusread.Live

// liveOf is name's session that runs now (statusread.Reader.LiveOf).
func liveOf(d paths.Dirs, f *formation.Formation, reads []spec.SessionRead, name, dir, recorded string) (live, int, []live) {
	return reader(d, f.Project).LiveOf(reads, name, dir, recorded)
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

// short8 is a session id as the plan shows it (statusread.ShortID).
func short8(id string) string { return statusread.ShortID(id) }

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
		con.Info("%s", con.Attn(statusread.ResumedOutside(name, l, recorded)+": the stand-down asks "+short8(l.Session)+", and its record names it once the stop is accepted"))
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
