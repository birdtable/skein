package cmd

// What team and remove need of an agent's session: whether it runs and
// what it has not saved, a stand-down and a start on its recorded
// session. The reading is built here; the stand-down and the start are
// stop's and start's own (lifecycle_run.go), behind Lifecycle so the tests
// drive every branch with a fake.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Lifecycle reads and moves one agent's session.
type Lifecycle interface {
	// Settled reads whether t could leave its session now: whether it
	// runs, and, when it does not, what its worktree has not saved. It
	// only reads.
	Settled(ctx context.Context, t Target) Settle
	// StandDown asks t's running session to save its work and stop, and
	// returns once it is settled and closed. It never types, and never
	// kills.
	StandDown(ctx context.Context, t Target) error
	// Start starts t through the project's launcher: on its recorded
	// session when resume is true, fresh otherwise.
	Start(ctx context.Context, t Target, resume bool) error
}

// A Target is one roster agent, where it works and the session it last had.
type Target struct {
	// Dirs is skein's folders, read once at the command's start.
	Dirs      paths.Dirs
	Formation *formation.Formation
	Agent     formation.Agent
	// Dir is its worktree.
	Dir string
	// Session is its binding's session id, "" when it has none.
	Session string
	// Hold is whether a stand-down holds it down from a running watch
	// first, as stop does: remove's, whose agent is not to come back. Without
	// it the watch started a removed agent again in the moment between its
	// close and the roster's write.
	Hold bool
}

// A Settle is what Settled read.
type Settle struct {
	Running bool
	// Unsaved is each thing a stop refuses over, as a person reads it.
	Unsaved []string
	// Unread is what could not be read, "" when everything was: the
	// agent may be running, or may have work that is not saved.
	Unread string
	// Beside is why nothing of the agent's may be deleted or moved, whatever
	// the rest says: a session not its own works in its folder (besideIn).
	// remove and rename read it.
	Beside string
}

// Life is the Lifecycle the commands use. Tests put a fake in its place.
var Life Lifecycle = machineLife{}

// machineLife reads this machine: Claude's list in every config home, and
// the worktree's git status.
type machineLife struct{}

// listSessions is every config home's session list, and what could not be
// read; a variable so the tests hand it a list.
var listSessions = func(ctx context.Context, d paths.Dirs) ([]spec.SessionRead, []string, error) { //nolint:gochecknoglobals // test seam: a test puts its own in its place
	reads, unread, _, err := readListing(ctx, d)
	return reads, unread, err
}

// readListing is every config home's sessions, what could not be read, and
// noList, each home whose own list could not be (also in unread); a
// variable so the tests hand it one.
var readListing = func(ctx context.Context, d paths.Dirs) (reads []spec.SessionRead, unread, noList []string, err error) { //nolint:gochecknoglobals // test seam: a test puts its own in its place
	_, homes, unread, err := machineHomesIn(ctx, d)
	if err != nil {
		return nil, nil, nil, err
	}
	l := sessions(ctx, homes)
	return l.Reads, append(unread, l.Unread...), l.NoList, nil
}

// noHomes is the start of the reason a reading gives when no config home
// could be found.
const noHomes = "could not find Claude's config homes: "

// readGit is a worktree's git status; a variable so the tests hand one in.
var readGit = gitread.Read

// Settled reads the runtime's list in every home, then the worktree.
func (machineLife) Settled(ctx context.Context, t Target) Settle {
	cands, unbound := candidates(ctx, t.Dirs, t.Formation)
	s := readRunning(ctx, t.Dirs, t.Agent.Name, cands, unbound)
	if s.Unread != "" || s.Running {
		// A running session's worktree is its stand-down's to settle.
		return s
	}
	s.Unsaved, s.Unread = unsaved(ctx, t.Dir)
	return s
}

// readRunning is whether agent's session runs, by every home's list read now
// and matched among cands (running).
func readRunning(ctx context.Context, d paths.Dirs, agent string, cands []contract.Candidate, unbound map[string]string) Settle {
	reads, unread, err := listSessions(ctx, d)
	if err != nil {
		return Settle{Unread: noHomes + err.Error()}
	}
	s := running(agent, cands, unbound, reads, unread)
	s.Beside = besideIn(agent, cands, reads)
	return s
}

// sessionAlive is skein's own reading, over sr's folders, of whether an agent's session runs,
// for a launcher that holds a workspace by it: the runtime's list in
// every home and the record's pid, matched to the roster's agents as status
// matches them, and agent in dir, the folder the launcher recorded, when the
// roster no longer names it (an orphan's). It is read afresh at each ask,
// since a watch lives for days. runs, or what could not be read.
//
// A home whose own list could not be read makes it unread whatever the
// records say: the records stand in for the list's state, and a record
// with a dead pid reads as gone, but a session the records miss may run
// (as status's blind marks every agent unknown then). Holding is the safe
// side, so a move or an archive waits for a list that reads. So is a session
// not the agent's that works in its folder or below it (besideIn).
func (sr statusRead) sessionAlive(f *formation.Formation) func(ctx context.Context, agent, dir string) (bool, string) {
	return func(ctx context.Context, agent, dir string) (bool, string) {
		return sr.aliveBut(ctx, f, agent, dir, closedSession{})
	}
}

// A closedSession is one a stop has just closed: its id, and its process, 0
// where none was read. The zero one is none.
type closedSession struct {
	ID  string
	PID int
}

// aliveBut is sessionAlive's reading without the session closed names, which
// the list may still hold as its process exits. Another process in the same
// conversation, resumed by hand, still counts.
func (sr statusRead) aliveBut(ctx context.Context, f *formation.Formation, agent, dir string, closed closedSession) (bool, string) {
	reads, unread, noList, err := readListing(ctx, sr.dirs)
	if err != nil {
		return false, noHomes + err.Error()
	}
	if len(noList) > 0 {
		return false, "the runtime's own session list could not be read, so a session its records miss may run: " + strings.Join(noList, "; ")
	}
	if closed.ID != "" {
		if len(contract.Others(state.Holders(reads, closed.ID, liveness), closed.PID, false)) > 0 {
			return true, ""
		}
		reads = slices.DeleteFunc(slices.Clone(reads), func(rd spec.SessionRead) bool { return rd.Record.SessionID == closed.ID })
	}
	cands, unbound := candidates(ctx, sr.dirs, f)
	if !slices.ContainsFunc(cands, func(c contract.Candidate) bool { return c.Agent == agent }) {
		more, bad := observe.Candidates(ctx, bound.Read, sr.dirs, f.Project, []observed.Member{{Name: agent, Dir: dir}})
		cands = append(cands, more...)
		for a, err := range bad {
			unbound[a] = err.Error()
		}
	}
	s := running(agent, cands, unbound, reads, unread)
	if !s.Running && s.Unread == "" {
		s.Unread = besideIn(agent, cands, reads)
	}
	return s.Running, s.Unread
}

// running is whether agent's session is among reads, matched among cands
// by the candidates' order: a session that could not be read, or a home that could
// not, may be it.
func running(agent string, cands []contract.Candidate, unbound map[string]string, reads []spec.SessionRead, unread []string) Settle {
	if why := unbound[agent]; why != "" {
		return Settle{Unread: "its binding could not be read: " + why}
	}
	p := observe.Match(reads, cands).Living(func(rd spec.SessionRead) spec.Tri { return observe.Alive(rd, liveness) })
	mine, unreadable := p.Found[agent], p.Unreadable
	switch {
	case len(mine) > 1:
		return Settle{Unread: fmt.Sprintf("%d sessions match %s", len(mine), agent)}
	case len(mine) == 1 && mine[0].Err != nil:
		return Settle{Unread: "its session record could not be read: " + mine[0].Err.Error()}
	case len(mine) == 1:
		switch observe.Alive(mine[0], liveness) {
		case spec.Yes:
			return Settle{Running: true}
		case spec.Unread:
			return Settle{Unread: "could not tell whether its session's process still runs"}
		}
		return Settle{}
	case unreadable > 0:
		return Settle{Unread: plural(unreadable, "session record", "session records") + " could not be read, and may be its"}
	case len(unread) > 0:
		return Settle{Unread: "not read: " + strings.Join(unread, "; ")}
	}
	return Settle{}
}

// unsaved is what dir holds that is not committed or not pushed. A
// worktree that was never made holds nothing.
func unsaved(ctx context.Context, dir string) ([]string, string) {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, ""
	}
	g, err := readGit(ctx, dir)
	if err != nil {
		return nil, "could not read its worktree's git status: " + err.Error()
	}
	var out []string
	if g.Dirty != nil && *g.Dirty > 0 {
		names := strings.Join(g.Paths, ", ")
		if more := *g.Dirty - len(g.Paths); more > 0 {
			names += fmt.Sprintf(" and %d more", more)
		}
		out = append(out, fmt.Sprintf("%s not committed: %s", plural(*g.Dirty, "path", "paths"), names))
	}
	switch {
	case g.Unpushed != nil && *g.Unpushed > 0:
		out = append(out, fmt.Sprintf("%s on %s not pushed", plural(*g.Unpushed, "commit", "commits"), g.Branch))
	case g.Unpushed == nil:
		out = append(out, "what is unpushed on "+g.Branch+" is not known: "+g.Why)
	}
	return out, ""
}

// target is a's Target in f, under the folders d: its worktree and its
// binding's session.
func target(ctx context.Context, d paths.Dirs, f *formation.Formation, a formation.Agent) Target {
	t := Target{Dirs: d, Formation: f, Agent: a}
	t.Dir, _ = f.AgentDir(d, a) //nolint:errcheck // no folder is the target's empty Dir, as on main (the line only takes the run's Dirs)
	if b, err := bound.Read(ctx, d, f.Project, a.Name); err == nil {
		t.Session = b.SessionID
	}
	return t
}

// sessionLine says which session an agent keeps, as a plan prints it.
func sessionLine(d paths.Dirs, f *formation.Formation, name string) string {
	b, err := bound.Read(rootCtx(), d, f.Project, name)
	switch {
	case errors.Is(err, bound.ErrNone):
		return "no session yet, so its first start is fresh"
	case err != nil:
		return "its session, which could not be read: " + err.Error()
	}
	return "its session " + short(b.SessionID)
}

// short is a session id as a plan prints it.
func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// sourcesOf is what observe reads on this machine: the runtime's own list in
// homes, then its records, and the process table. It is the one place the
// commands hand observe its adapters.
func sourcesOf(homes []spec.Home) observe.Sources {
	return observe.Sources{Alive: liveness, Sessions: func(ctx context.Context) ([]spec.SessionRead, []string, []string) {
		l := spec.Wired.Runtime("").Sessions.List(ctx, liveness, homes)
		return l.Reads, l.Unread, l.NoList
	}}
}
