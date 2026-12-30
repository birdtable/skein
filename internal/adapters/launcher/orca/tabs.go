package orca

// The tabs skein made for an agent. A restart ends every terminal, and Orca
// brings each tab back under a new handle, on a desktop with a new shell and on
// a Linux server with none: of all its marks only the tab and the leaf stay. A
// start closes such a tab first, so a click on it later finds nothing.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptTabs is how many of an agent's tabs are remembered. One a person closed
// is never seen again, so without an end the file would only grow.
const keptTabs = 20

// consoles are what Windows runs beside a shell with nothing in it.
//
//nolint:gochecknoglobals // a table, never written
var consoles = []string{"conhost", "openconsole"}

// waits is whether the program called name, a bare one, is a shell on this
// system, which waits for a line. One go-shell knows and writes no line for,
// as fish, is one too.
func waits(name string) bool {
	d, err := shell.ProgramDialect(shell.LocalSystem(), name)
	return d != 0 || errors.Is(err, shell.ErrNoDialect)
}

// elsewhere is whether the program called name, a bare one, runs another
// system's shell here, whose programs this one's process table does not show.
func elsewhere(name string) bool {
	_, err := shell.ProgramDialect(shell.LocalSystem(), name)
	return errors.Is(err, shell.ErrOtherSystem)
}

// tabs is the pane key, "<tab>:<leaf>", of each tab skein made for agent and
// does not know closed, oldest first, from <state>/<project>/orca/<agent>.tabs.
func (l *Launcher) tabs(project, agent string) ([]string, error) {
	p, err := l.file(project, agent)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(strings.TrimSuffix(p, ".json") + ".tabs")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var keys []string
	if err == nil {
		err = json.Unmarshal(b, &keys)
	}
	if err != nil {
		return nil, fmt.Errorf("%s's record of its Orca tabs: %w", agent, err)
	}
	return keys, nil
}

// retab writes agent's tabs as change makes them.
func (l *Launcher) retab(project, agent string, change func([]string) []string) (err error) {
	keys, err := l.tabs(project, agent)
	if err != nil {
		return err
	}
	keys = change(keys)
	b, err := json.Marshal(keys[max(0, len(keys)-keptTabs):])
	if err != nil {
		return err
	}
	root, _, err := l.private(project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return write.FileIn(root, agent+".tabs", append(b, '\n'), write.Mode(0o600))
}

// remember keeps the tab named key, "" where Orca named none.
func (l *Launcher) remember(project, agent, key string) error {
	if key == "" {
		return nil
	}
	return l.retab(project, agent, func(ks []string) []string { return append(ks, key) })
}

// closed forgets the tab named key.
func (l *Launcher) closed(project, agent, key string) error {
	if key == "" {
		return nil
	}
	return l.retab(project, agent, func(ks []string) []string {
		return slices.DeleteFunc(ks, func(k string) bool { return k == key })
	})
}

// Left is each old tab of agent's its last start left open, with why.
func (l *Launcher) Left(project, agent string) []string {
	v, _ := l.left.Load(spec.SessionName(project, agent))
	said, _ := v.([]string) //nolint:errcheck // none is nil
	return said
}

// tidy goes through agent's old tabs that Orca lists, before argv is started
// in a new one. One nobody used since it came back is closed. One in use is a
// person's by now: it is left, and Left names it. One where the agent itself
// may run ends the start; that no claude elsewhere holds its conversation is
// the caller's check, made as it launches.
//
// One nobody opened since the restart is in no list and no command of Orca's
// closes it: it stays remembered, for the next start.
func (l *Launcher) tidy(ctx context.Context, project, agent string, argv []string) error {
	name := spec.SessionName(project, agent)
	l.left.Delete(name)
	keys, err := l.tabs(project, agent)
	if err != nil || len(keys) == 0 {
		return err
	}
	ts, err := l.terminals(ctx)
	if err != nil {
		return err
	}
	ts = slices.DeleteFunc(ts, func(t terminal) bool { return !slices.Contains(keys, t.pane()) })
	if len(ts) == 0 {
		return nil
	}
	pids, err := l.pids(ctx)
	if err != nil {
		return fmt.Errorf("what runs in %s's old tab in Orca, terminal %s, is unread, so nothing was started: %w", name, ts[0].Handle, err)
	}
	var left []string
	for _, t := range ts {
		var why string
		if pid := pids[t.pane()]; pid <= 0 && !t.Connected && t.Verdict == hostExited {
			why = l.sweep(ctx, project, agent, t)
		} else {
			sh, used, err := l.inside(t, pid, argv)
			if err != nil {
				return fmt.Errorf("%s may still run in its old tab in Orca, terminal %s, so nothing was started: %w. Close that tab yourself, then start %s again", name, t.Handle, err, agent)
			}
			if why = used; why == "" {
				why = l.shut(ctx, project, agent, t, sh)
			}
		}
		if why != "" {
			left = append(left, "terminal "+t.Handle+" in Orca: "+why)
		}
	}
	l.left.Store(name, left)
	return nil
}

// shut closes t, whose shell is sh, and no pane a person split off beside it, or
// is why it is still open. It is asked about again first: someone may have
// typed in it since it was listed.
func (l *Launcher) shut(ctx context.Context, project, agent string, t terminal, sh spec.Proc) string {
	now, err := l.show(ctx, t.Handle)
	if err == nil && !untouched(now, sh) {
		return used
	}
	if err == nil {
		err = l.ask(ctx, &struct{}{}, "terminal", "close", "--terminal", t.Handle)
	}
	if err != nil && !is(err, codeStale) {
		return "it could not be closed: " + err.Error()
	}
	if err := l.ended(ctx, marks{Handle: t.Handle, Incarnation: t.Incarnation, PID: sh.PID, Started: sh.Start}, l.wait(0)); err != nil {
		return "it was closed, and its shell has not ended: " + err.Error()
	}
	if err := l.closed(project, agent, t.pane()); err != nil {
		return "it was closed, and is still on record: " + err.Error()
	}
	return ""
}

// sweep closes t, a tab Orca brought back with no shell in it, or is why it is
// still open. There is no process to ask about or to wait for.
func (l *Launcher) sweep(ctx context.Context, project, agent string, t terminal) string {
	if err := l.ask(ctx, &struct{}{}, "terminal", "close", "--terminal", t.Handle); err != nil && !is(err, codeStale) {
		return "it could not be closed: " + err.Error()
	}
	if err := l.closed(project, agent, t.pane()); err != nil {
		return "it was closed, and is still on record: " + err.Error()
	}
	return ""
}

// inside is t's shell, pid, once what runs in t is known not to be argv's
// program, which is an error, as is anything that hides it. why is what use
// someone made of t, "" where none.
func (l *Launcher) inside(t terminal, pid int, argv []string) (sh spec.Proc, why string, err error) {
	if pid <= 0 {
		return sh, "", errors.New("orca named no process for it, so what runs in it is unread")
	}
	ps, err := l.procs()
	if err != nil {
		return sh, "", err
	}
	table, err := ps.ReadTable()
	if err != nil {
		return sh, "", err
	}
	tree := table.Tree(pid)
	if len(tree) == 0 || tree[0].Start == "" {
		return sh, "", fmt.Errorf("its shell, pid %d, is not in the process table, so what runs in it is unread", pid)
	}
	sh = tree[0]
	for i, p := range tree {
		switch n := bare(p.Name); {
		case n == "":
			return sh, "", fmt.Errorf("the name of pid %d in it is unread", p.PID)
		case len(argv) > 0 && n == bare(argv[0]):
			return sh, "", fmt.Errorf("%s, pid %d, runs in it", p.Name, p.PID)
		case elsewhere(n):
			return sh, "", fmt.Errorf("%s, pid %d, runs in it, and what runs in there is unread", p.Name, p.PID)
		case i == 0 && !waits(n), i > 0 && !slices.Contains(consoles, n):
			why = cmp.Or(why, fmt.Sprintf("%s, pid %d, runs in it", p.Name, p.PID))
		}
	}
	if why == "" && !untouched(t, sh) {
		why = used
	}
	return sh, why, nil
}

// used is why a tab with nothing but a shell in it is left. A loop in the
// shell itself is no process, and a half typed line none either.
const used = "it was used since it came back, or when it last printed is unread"

// settling is how long a shell takes to print its first prompt. Seen in Orca
// 1.4.259 on Windows: 1.1 to 2.2 s after its birth and never again, not as its
// workspace was opened, left or split; a line half typed moved it.
const settling = 5 * time.Second

// untouched is whether t printed nothing since its shell, sh, first asked for
// a line: whatever a person types there is printed.
func untouched(t terminal, sh spec.Proc) bool {
	if t.Printed == nil || sh.Born.IsZero() {
		return false
	}
	after := time.UnixMilli(*t.Printed).Sub(sh.Born)
	return after > -time.Second && after <= settling // a birth is read to the second on some systems
}

// bare is a program's name in small letters, with no folder, no ending this
// system gives a program's file and no login shell's dash.
func bare(name string) string {
	return strings.TrimPrefix(strings.ToLower(proc.LocalProgramName(name)), "-")
}

// pids is the pid of each terminal's shell, by pane key: list leaves it out.
func (l *Launcher) pids(ctx context.Context) (map[string]int, error) {
	var r struct {
		Worktrees *[]struct {
			Sessions []struct {
				PaneKey string `json:"paneKey"`
				PID     int    `json:"pid"`
			} `json:"sessions"`
		} `json:"worktrees"`
	}
	if err := l.ask(ctx, &r, "diagnostics", "memory"); err != nil {
		return nil, err
	}
	if r.Worktrees == nil {
		return nil, errors.New("orca diagnostics memory named no terminals")
	}
	pids := map[string]int{}
	for _, w := range *r.Worktrees {
		for _, s := range w.Sessions {
			pids[s.PaneKey] = s.PID
		}
	}
	return pids, nil
}
