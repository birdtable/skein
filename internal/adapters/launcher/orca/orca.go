// Package orca is the launcher through Orca, the desktop app: each agent is
// a terminal in it, made through Orca's own command line. Orca must be
// running and must know the agent's repo; skein opens no app and adds no
// project to a person's Orca, and says what to run instead.
package orca

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Launcher is the launcher through Orca's CLI.
//
// A terminal is skein's when its handle, its incarnation, its pid and that
// process's start time are all what skein recorded as it made it. A person's
// terminal of the same title in the same folder has none of them, and is
// never listed as skein's, typed into or closed.
type Launcher struct {
	Run spec.Runner
	// Records is skein's state folder. Each terminal skein made has a record
	// at <Records>/<project>/orca/<agent>.json.
	Records string
	// Env reads the environment a session inherits; nil is the one the
	// start's context carries.
	Env func(string) string
	// Procs is the process table; nil is the one the build wired.
	Procs func() (spec.Processes, error)
	// Shell is the shell a start file is written for; 0 is this system's.
	Shell shell.Dialect

	left    sync.Map      // what each agent's last start left open, tabs.go
	closing time.Duration // a test's wait for a closed terminal's process; 0 is closing
}

// handleState is what a handle keeps beside Orca's handle, its key.
type handleState struct {
	Project string `json:"project"`
	marks
}

// closing is how long a closed terminal's process is given to end.
const closing = 10 * time.Second

// Name is "orca".
func (*Launcher) Name() string { return program }

// Capabilities is what it can do: Orca hosts a command line and types into
// it. It has no label, so skein's record is what List goes by; it owns no
// resume, and its terminals end with the machine.
func (*Launcher) Capabilities() spec.LauncherCaps {
	return spec.LauncherCaps{Argv: true, Send: true, Kept: "terminal"}
}

func (l *Launcher) procs() (spec.Processes, error) {
	if l.Procs != nil {
		return l.Procs()
	}
	return spec.WiredProcesses()
}

// alive is whether the process m names still runs, Unread with why.
func (l *Launcher) alive(m marks) (spec.Tri, error) {
	if m.PID <= 0 {
		return spec.Unread, fmt.Errorf("orca named no process for terminal %s", m.Handle)
	}
	ps, err := l.procs()
	if err != nil {
		return spec.Unread, err
	}
	if a := ps.Alive(m.PID, m.Started); a != spec.Unread {
		return a, nil
	}
	return spec.Unread, fmt.Errorf("whether pid %d still runs could not be read", m.PID)
}

// Start runs c in a terminal of its own. Anything it can't read ends it, and
// nothing is tried twice: a start whose answer was lost may be running.
func (l *Launcher) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	d := l.Shell
	if d == 0 {
		d = here()
	}
	text, err := l.script(ctx, d, c)
	if err != nil {
		return spec.Handle{}, fmt.Errorf("the session's command for Orca: %w", err)
	}
	if err := l.free(ctx, project, agent); err != nil {
		return spec.Handle{}, err
	}
	if err := l.tidy(ctx, project, agent, c.Argv); err != nil {
		return spec.Handle{}, err
	}
	host, err := l.host(ctx)
	if err != nil {
		return spec.Handle{}, err
	}
	f, err := l.write(project, agent, d, text)
	if err != nil {
		return spec.Handle{}, fmt.Errorf("writing %s's start file: %w", agent, err)
	}
	// before Orca is asked, so a skein that dies from here on leaves word
	if err := l.put(project, agent, record{Pending: f.path, Dir: c.Dir, At: time.Now().UTC()}); err != nil {
		_, derr := f.drop()
		return spec.Handle{}, fmt.Errorf("%s was not started, for its record can't be written: %w", agent, errors.Join(err, derr))
	}
	t, err := l.create(ctx, f, d, c.Dir, spec.SessionName(project, agent))
	if err != nil {
		runs, err := l.lost(f, project, agent, c.Dir, err)
		if !runs {
			return spec.Handle{}, err
		}
		return l.unmarked(project, agent, spec.SessionName(project, agent)), err
	}
	m, err := l.mark(ctx, t, host)
	if err == nil {
		err = l.remember(project, agent, t.pane())
	}
	if err == nil {
		err = l.put(project, agent, record{marks: m, Tab: t.pane(), Dir: c.Dir, At: time.Now().UTC()})
	}
	if err != nil {
		runs, err := l.undo(ctx, f, project, agent, t, fmt.Errorf("%s's terminal can't be known again, so it was not kept: %w", agent, err))
		if !runs {
			return spec.Handle{}, err
		}
		return l.unmarked(project, agent, t.Handle), err
	}
	return spec.NewHandle(l.Name(), agent, t.Handle, handleState{Project: project, marks: m}), nil
}

// unmarked is the handle of a terminal that runs, or may, though its start
// did not finish: key is its own where Orca named it, else the name a person
// looks for. It has no marks, so nothing of skein's closes or types into it.
func (l *Launcher) unmarked(project, agent, key string) spec.Handle {
	return spec.NewHandle(l.Name(), agent, key, handleState{Project: project})
}

// free is nil where no terminal skein made for agent runs, or may.
func (l *Launcher) free(ctx context.Context, project, agent string) error {
	r, ok, err := l.get(project, agent)
	if err != nil || !ok {
		return err
	}
	if r.Pending != "" {
		p, err := l.file(project, agent)
		if err != nil {
			return err
		}
		return fmt.Errorf("%s may be running: a start at %s ended before its terminal was known, so nothing was started. Look in Orca for %s, close it if it is there, then delete %s", agent, r.At.Format("2 Jan 15:04:05Z"), spec.SessionName(project, agent), p)
	}
	hold, err := l.holds(ctx, project, agent, r.marks)
	switch hold {
	case spec.HoldGone:
		return nil
	case spec.HoldHeld:
		return fmt.Errorf("%s already runs in Orca's terminal %s, pid %d", agent, r.Handle, r.PID)
	case spec.HoldUnread:
	}
	return fmt.Errorf("whether %s still runs in Orca's terminal %s is unread, so nothing was started: %w", agent, r.Handle, err)
}

// create asks Orca for a terminal in dir that runs f.
func (l *Launcher) create(ctx context.Context, f startFile, d shell.Dialect, dir, title string) (terminal, error) {
	argv, err := f.flags(d, dir, title)
	if err != nil {
		return terminal{}, err
	}
	var r struct {
		Terminal terminal `json:"terminal"`
	}
	if err := l.ask(ctx, &r, argv...); err != nil {
		return terminal{}, err
	}
	if r.Terminal.Handle == "" {
		return terminal{}, errors.New("orca terminal create named no terminal")
	}
	return r.Terminal, nil
}

// lost is err, a create that named no terminal, with what is known of the
// program: not run where its start file was still there to remove, and then
// the pending record goes too. runs is whether it may.
func (l *Launcher) lost(f startFile, project, agent, dir string, err error) (runs bool, why error) {
	was, derr := f.drop()
	if was {
		derr = l.settle(project, agent, f)
	}
	switch {
	case was && derr != nil:
		return false, fmt.Errorf("%s was not started, and its pending record stays: %w", agent, errors.Join(err, derr))
	case derr != nil:
		return true, fmt.Errorf("%s was not started, or may be running: its start file %s could not be removed: %w", agent, f.path, errors.Join(err, derr))
	case !was:
		return true, fmt.Errorf("%s may be running: Orca took its start file and named no terminal, so look in Orca before you start it again: %w", agent, err)
	case is(err, codeNoFolder):
		return false, fmt.Errorf("orca does not know %s, and skein adds nothing to your Orca: run %s, once a repo, then start %s again: %w", dir, l.repoAdd(dir), agent, err)
	}
	return false, fmt.Errorf("%s was not started: %w", agent, err)
}

// repoAdd is the line that makes the repo of the worktree at dir known to
// Orca, for a person to paste. Where the main clone can't be read off dir, or
// can't be quoted, the path is left to them.
func (l *Launcher) repoAdd(dir string) string {
	d := l.Shell
	if d == 0 {
		d = here()
	}
	if clone := mainClone(dir); clone != "" {
		if line, err := shell.Quote(d, []string{program, "repo", "add", "--path", clone}); err == nil {
			return line
		}
	}
	return program + " repo add --path <the repo's main clone>"
}

// mainClone is the main checkout of the repository dir is in, read from its
// .git without running git (R8); "" where that does not say.
func mainClone(dir string) string {
	dot := filepath.Join(dir, ".git")
	if fi, err := os.Stat(dot); err != nil {
		return ""
	} else if fi.IsDir() {
		return dir
	}
	b, err := os.ReadFile(dot) //nolint:gosec // the agent's folder, named by the caller
	if err != nil {
		return ""
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return ""
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	trees := filepath.Dir(filepath.Clean(gitdir))
	if common := filepath.Dir(trees); filepath.Base(trees) == "worktrees" && filepath.Base(common) == ".git" {
		return filepath.Dir(common)
	}
	return ""
}

// mark is what t is known by from now on. A terminal whose process is not
// under the terminal host is one Orca would not keep, and is refused.
func (l *Launcher) mark(ctx context.Context, t terminal, host int) (marks, error) {
	if host == 0 { // it had exited, and this terminal started it again
		var err error
		if host, err = l.host(ctx); err != nil {
			return marks{}, err
		}
	}
	ps, err := l.procs()
	if err != nil {
		return marks{}, err
	}
	table, err := ps.ReadTable()
	if err != nil {
		return marks{}, err
	}
	p, ok := table[t.PID]
	m := marks{Handle: t.Handle, Incarnation: t.Incarnation, PID: t.PID, Started: p.Start}
	switch {
	case !ok:
		return marks{}, fmt.Errorf("its process, pid %d, is not in the process table", t.PID)
	case !m.whole():
		return marks{}, errors.New("orca or the process table left out a mark")
	case !under(table, p, host):
		return marks{}, fmt.Errorf("pid %d is not under Orca's terminal host, pid %d, so it would end with Orca", t.PID, host)
	}
	return m, nil
}

// under says whether p descends from host. On Linux, Orca has a process of
// its own between the terminal host and each shell.
func under(table spec.ProcTable, p spec.Proc, host int) bool {
	// bounded: a reused parent pid can make a table's chain a ring
	for range 4 {
		if host > 0 && p.PPID == host {
			return true
		}
		up, ok := table[p.PPID]
		if !ok {
			break
		}
		p = up
	}
	return false
}

// undo closes t, made a moment ago, and is why. The pending record goes only
// once Orca closed it and its process ended: one that may run on is said by
// handle and pid, runs, and the record keeps the next start from a second copy.
func (l *Launcher) undo(ctx context.Context, f startFile, project, agent string, t terminal, why error) (runs bool, _ error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), Timeout)
	defer cancel()
	_, derr := f.drop()
	err := l.ask(ctx, &struct{}{}, "terminal", "close", "--terminal", t.Handle)
	if err == nil {
		err = l.ended(ctx, marks{Handle: t.Handle, PID: t.PID}, l.wait(0))
	}
	if err != nil {
		return true, fmt.Errorf("%w; and it may still be open, terminal %s, pid %d: close it in Orca: %w", why, t.Handle, t.PID, errors.Join(err, derr))
	}
	return false, errors.Join(why, derr, l.settle(project, agent, f))
}

// wait is how long a closed terminal's process is given to end, grace or more.
func (l *Launcher) wait(grace time.Duration) time.Duration {
	if l.closing > 0 {
		return max(grace, l.closing)
	}
	return max(grace, closing)
}

// Resume is not Orca's: a resume is a new start with the runtime's resume
// command line.
func (*Launcher) Resume(context.Context, spec.Handle, spec.Command) (spec.Handle, error) {
	return spec.Handle{}, spec.ErrNotSupported
}

// ours is h's project and marks: ErrOutside for a handle that carries none,
// which no start of skein's gave.
func (l *Launcher) ours(h spec.Handle) (handleState, error) {
	if err := spec.CheckHandle(l.Name(), h); err != nil {
		return handleState{}, err
	}
	var s handleState
	if len(h.State) > 0 {
		if err := json.Unmarshal(h.State, &s); err != nil {
			return handleState{}, fmt.Errorf("%s's handle: %w", h.Agent, err)
		}
	}
	if !s.whole() || s.Handle != h.Key {
		return handleState{}, fmt.Errorf("orca's terminal %s: %w", h.Key, spec.ErrOutside)
	}
	return s, nil
}

// holds is whether the terminal m names is held. It is gone only where Orca
// says so and its process has ended too: a terminal Orca lost whose process
// runs on is unread, or a start would make a second copy. One that is held
// must still have its record.
func (l *Launcher) holds(ctx context.Context, project, agent string, m marks) (spec.Hold, error) {
	t, err := l.show(ctx, m.Handle)
	if err != nil && !is(err, codeStale) {
		return spec.HoldUnread, err
	}
	live, perr := l.alive(m)
	if perr != nil {
		return spec.HoldUnread, perr
	}
	if err != nil || !t.Connected || t.Incarnation != m.Incarnation {
		if live == spec.Yes {
			return spec.HoldUnread, fmt.Errorf("orca no longer holds terminal %s, and its process, pid %d, still runs", m.Handle, m.PID)
		}
		return spec.HoldGone, nil
	}
	r, ok, err := l.get(project, agent)
	switch {
	case err != nil:
		return spec.HoldUnread, err
	case !ok || r.marks != m:
		return spec.HoldUnread, fmt.Errorf("orca's terminal %s is not in skein's record of %s: %w", m.Handle, agent, spec.ErrOutside)
	case live != spec.Yes:
		return spec.HoldUnread, fmt.Errorf("orca holds terminal %s, and the process skein started in it, pid %d, has ended", m.Handle, m.PID)
	}
	return spec.HoldHeld, nil
}

// State is whether h is held, gone with its exit status where Orca kept it,
// or unread: Orca not running is unread, never gone.
func (l *Launcher) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	s, err := l.ours(h)
	if err != nil {
		return spec.Holding{}, h, err
	}
	hold, err := l.holds(ctx, s.Project, h.Agent, s.marks)
	out := spec.Holding{Is: hold}
	if hold == spec.HoldGone {
		out.Exit = l.exit(ctx, s.Handle)
	}
	return out, h, err
}

// Close closes h's terminal once every mark agrees, and waits for its
// process to end. A closed one closes again without an error.
func (l *Launcher) Close(ctx context.Context, h spec.Handle, grace time.Duration) error {
	s, err := l.ours(h)
	if err != nil {
		return err
	}
	hold, err := l.holds(ctx, s.Project, h.Agent, s.marks)
	switch hold {
	case spec.HoldGone:
		return l.forget(s.Project, h.Agent, s.marks)
	case spec.HoldUnread:
		return err
	case spec.HoldHeld:
	}
	r, _, err := l.get(s.Project, h.Agent)
	if err != nil {
		return err
	}
	if err := l.ask(ctx, &struct{}{}, "terminal", "close", "--terminal", s.Handle); err != nil && !is(err, codeStale) {
		return err
	}
	if err := l.ended(ctx, s.marks, l.wait(grace)); err != nil {
		return err
	}
	if err := l.closed(s.Project, h.Agent, r.Tab); err != nil {
		return err
	}
	return l.forget(s.Project, h.Agent, s.marks)
}

// ended waits up to wait for the process m names to end.
func (l *Launcher) ended(ctx context.Context, m marks, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		live, err := l.alive(m)
		if err != nil || live == spec.No {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("orca closed terminal %s, and its process, pid %d, still runs", m.Handle, m.PID)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Send types text into h and presses Enter, once every mark agrees.
func (l *Launcher) Send(ctx context.Context, h spec.Handle, text string) error {
	handle, err := l.held(ctx, h)
	if err != nil {
		return err
	}
	return l.enter(ctx, h, handle, "--text", text)
}
