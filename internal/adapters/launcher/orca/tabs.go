package orca

// The tabs skein made for an agent. A restart ends every terminal, and Orca
// brings each tab back with a new shell under a new handle: of all its marks
// only the tab and the leaf stay. A start closes such a tab first, so a click
// on it later finds nothing.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptTabs is how many of an agent's tabs are remembered. One a person closed
// is never seen again, so without an end the file would only grow.
const keptTabs = 20

// consoles are what Windows runs beside a shell with nothing in it.
var consoles = []string{"conhost.exe", "OpenConsole.exe"} //nolint:gochecknoglobals // a table, never written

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

// tidy closes each old tab of agent's that Orca lists, once its shell is seen
// to run nothing. One in use, or unread, is left as it is and ends the start.
// One nobody opened since the restart is in no list and no command of Orca's
// closes it: it stays remembered, for the next start.
func (l *Launcher) tidy(ctx context.Context, project, agent string) error {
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
	name := spec.SessionName(project, agent)
	pids, err := l.shells(ctx)
	if err != nil {
		return fmt.Errorf("what runs in %s's old tab in Orca is unread, so it was not closed and nothing was started: %w", name, err)
	}
	for _, t := range ts {
		m, err := l.idle(t, pids[t.pane()])
		if err != nil {
			return fmt.Errorf("%s's old tab in Orca, terminal %s, was not closed and nothing was started: %w. Close that tab yourself, then start %s again", name, t.Handle, err, agent)
		}
		if err := l.ask(ctx, &struct{}{}, "terminal", "close", "--terminal", t.Handle); err != nil && !is(err, codeStale) {
			return fmt.Errorf("closing %s's old tab in Orca, terminal %s: %w", name, t.Handle, err)
		}
		if err := l.ended(ctx, m, l.wait(0)); err != nil {
			return err
		}
		if err := l.closed(project, agent, t.pane()); err != nil {
			return err
		}
	}
	return nil
}

// idle is the marks of t, whose shell is pid, where that shell runs nothing.
func (l *Launcher) idle(t terminal, pid int) (marks, error) {
	if pid <= 0 {
		return marks{}, errors.New("orca named no process for it, so what runs in it is unread")
	}
	ps, err := l.procs()
	if err != nil {
		return marks{}, err
	}
	table, err := ps.ReadTable()
	if err != nil {
		return marks{}, err
	}
	shell, ok := table[pid]
	if !ok || shell.Start == "" {
		return marks{}, fmt.Errorf("its shell, pid %d, is not in the process table, so what runs in it is unread", pid)
	}
	for _, p := range table {
		if p.PPID == pid && p.PID != pid && !slices.Contains(consoles, p.Name) {
			return marks{}, fmt.Errorf("%s, pid %d, runs in it", p.Name, p.PID)
		}
	}
	return marks{Handle: t.Handle, Incarnation: t.Incarnation, PID: pid, Started: shell.Start}, nil
}

// shells is the pid of each terminal's shell, by pane key: list leaves it out.
func (l *Launcher) shells(ctx context.Context) (map[string]int, error) {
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
