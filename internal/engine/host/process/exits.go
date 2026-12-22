package process

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent's session is no child of the engine's: its launcher's server is
// its parent. So the engine has the system tell it as the process of a
// session ends, by the pid and start the session's binding holds, and keeps
// the end in the agent's state at once, with no round between. It learns of
// a binding from its own stream of commits. A binding with no pid or no
// start is not watched, since its pid may be another process's by now: that
// agent's end is its hook's session end, or the round's to see.

// An ExitWatch is the system's notice of processes ending. Add watches the
// process pid that started at start, and is false where it has ended
// already; Exits gives each pid taken once, as it ends, and is closed when
// the watch has ended, Err saying why.
type ExitWatch interface {
	Add(pid int, start string) (live bool, err error)
	Exits() <-chan int
	Err() error
}

// sessionEnder is a fleet's database that keeps the end of a session's
// process in its agent's state (store.Writer.EndSession).
type sessionEnder interface {
	EndSession(ctx context.Context, project, agent, session string, at time.Time) error
}

// movedBindings is the table a binding put or moved is told as; one a
// session's start makes is told as its event.
const movedBindings = "bindings"

// exits keeps the ends of the owned fleets' sessions' processes.
type exits struct {
	fl    *Fleets
	watch ExitWatch
	now   func() time.Time
	say   func(format string, a ...any)
	said  map[string]bool // each fault said once, by what it is of
	// watched is each process the watch holds, by its pid.
	watched map[int]watchedProc
	// ended is each fleet's bindings whose process has ended and whose end
	// is kept, so it is kept once; its key is there once the fleet is read.
	ended map[string]map[boundProc]bool
}

// watchedProc is a process watched: its start, and the fleet it is of.
type watchedProc struct{ start, project string }

// boundProc is an agent's session and the process it runs in.
type boundProc struct {
	agent, session string
	pid            int
	start          string
}

// watchExits keeps the end of each session's process in its agent's state
// until ctx ends, where c hands in the system's notice; a system that gives
// none is said once.
func (f *Fleets) watchExits(ctx context.Context, c Config, now func() time.Time) {
	if c.Exits == nil {
		return
	}
	say := said(c.Say)
	w, err := c.Exits(ctx)
	if err != nil {
		if ctx.Err() == nil {
			say("a session that crashes is seen at the next round, not at once: %v", err)
		}
		return
	}
	x := &exits{fl: f, watch: w, now: now, say: say, said: map[string]bool{}, watched: map[int]watchedProc{}, ended: map[string]map[boundProc]bool{}}
	x.run(ctx)
}

// run follows the commits and the exits until ctx ends.
func (x *exits) run(ctx context.Context) {
	moved, err := x.fl.Follow(ctx, spec.StreamCursor{})
	if err != nil {
		return // the engine is stopping
	}
	for name := range x.fl.databases() { // after the follow, so no binding falls between
		x.look(ctx, name)
	}
	for {
		select {
		case m, ok := <-moved:
			if !ok {
				return
			}
			if _, read := x.ended[m.Project]; !read || binds(m) {
				x.look(ctx, m.Project)
			}
		case pid, ok := <-x.watch.Exits():
			if !ok {
				if ctx.Err() == nil {
					x.say("a session that crashes is seen at the next round from now on, not at once: %v", x.watch.Err())
				}
				return
			}
			p := x.watched[pid]
			delete(x.watched, pid)
			x.lookAfter(ctx, p.project, pid, p.start)
		}
	}
}

// binds is whether m may have changed which process an agent's session is.
func binds(m spec.Moved) bool {
	return m.Table == movedBindings || (m.Table == spec.MovedEvents && m.What == spec.SpoolSessionStart)
}

// look reads the fleet project's bindings, watches each one's process, and
// keeps the end of each that has ended already.
func (x *exits) look(ctx context.Context, project string) { x.lookAfter(ctx, project, 0, "") }

// lookAfter is look once the process pid that started at start is told to
// have ended: it is taken as ended even while the system still lists it, as
// it does one its parent has not waited for. What the fleet's hooks kept
// unsent is taken in first, so a session resumed in a new process while the
// engine was down is not ended by its old one.
func (x *exits) lookAfter(ctx context.Context, project string, pid int, start string) {
	ctx = door.WithAsker(ctx, door.WorkerAsker) // the engine's own work keeps no database open
	x.fl.TakeIn(ctx, project)
	bs, end, err := x.bindings(ctx, project)
	if err != nil {
		if ctx.Err() == nil {
			x.once(project, "%s's sessions can't be read, so one that crashes is seen at the next round: %v", project, err)
		}
		return
	}
	delete(x.said, project)
	was, ended := x.ended[project], map[boundProc]bool{}
	x.ended[project] = ended
	for _, b := range bs {
		if b.PID == nil || *b.PID <= 0 || b.PIDStart == "" {
			continue
		}
		p := boundProc{agent: b.Agent, session: b.SessionID, pid: *b.PID, start: b.PIDStart}
		if was[p] {
			ended[p] = true
			continue
		}
		if (p.pid != pid || p.start != start) && x.live(project, p) {
			continue
		}
		if err := end(ctx, project, p.agent, p.session, x.now()); err != nil {
			if ctx.Err() == nil {
				x.say("%s: the end of %s's session could not be kept, so the next round sees it: %v", project, p.agent, err)
			}
			continue
		}
		ended[p] = true
	}
}

// live is whether p's process runs, watched from now on where it does. One
// that can't be read or watched is taken as running, said once.
func (x *exits) live(project string, p boundProc) bool {
	if w, ok := x.watched[p.pid]; ok && w.start == p.start {
		return true
	}
	live, err := x.watch.Add(p.pid, p.start)
	if err != nil {
		x.once(project+"/"+p.agent, "%s: %s's process %d can't be watched, so its crash is seen at the next round: %v", project, p.agent, p.pid, err)
		return true
	}
	if live {
		x.watched[p.pid] = watchedProc{start: p.start, project: project}
	}
	return live
}

// errKeepsNoEnds is a fleet's database that keeps no bindings, or no end of
// a session.
var errKeepsNoEnds = errors.New("its database keeps no session's end")

// bindings are the fleet project's bindings, and what keeps an end there;
// none where it has no database.
func (x *exits) bindings(ctx context.Context, project string) ([]spec.Binding, func(ctx context.Context, project, agent, session string, at time.Time) error, error) {
	rows, err := x.fl.Ledger(ctx, project, false)
	if err != nil || rows == nil {
		return nil, nil, err
	}
	l, lists := rows.(spec.BindingLister)
	e, ends := rows.(sessionEnder)
	if !lists || !ends {
		return nil, nil, errKeepsNoEnds
	}
	bs, err := l.Bindings(ctx, project)
	return bs, e.EndSession, err
}

// once says a line the first time key is seen, and again only once it is
// forgotten.
func (x *exits) once(key, format string, a ...any) {
	if !x.said[key] {
		x.said[key] = true
		x.say(format, a...)
	}
}
