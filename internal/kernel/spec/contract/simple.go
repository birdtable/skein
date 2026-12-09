package contract

// The five smaller slots' suites (#870): Notifier, Processes, Git, Forge and
// Service. Each has one adapter today and a fake, and each promise is R5's
// or R3's: what could not be read is unread or an error, never a zero, an
// empty list or a yes. Machine's suite follows its slot (X-198).

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A promise is one subtest of a suite: its name and the check.
type promise[C any] struct {
	name  string
	check func(*testing.T, C)
}

// hold runs each promise against a fresh case from factory.
func hold[C any](t *testing.T, factory func(*testing.T) C, ps []promise[C]) {
	t.Helper()
	for _, p := range ps {
		t.Run(p.name, func(t *testing.T) { p.check(t, factory(t)) })
	}
}

// A NotifierCase is a build's channel registry and an address it knows.
type NotifierCase struct {
	Channels spec.Channels
	Addr     string // an address the registry names a Notifier for
}

// Notifier checks spec.Channels: an empty channel is no Notifier, and
// nothing is sent, not a Notifier that answers a named error (61ebd754).
func Notifier(t *testing.T, factory func(*testing.T) NotifierCase) {
	t.Helper()
	hold(t, factory, []promise[NotifierCase]{
		{"an empty channel is no Notifier, and a warning", func(t *testing.T, c NotifierCase) {
			if n := c.Channels.Notifier(""); n != nil {
				t.Errorf("the empty channel is %s, want no Notifier", n.Name())
			}
			if c.Channels.Warning("") == "" {
				t.Error("the empty channel warns of nothing")
			}
		}},
		{"a named channel is a Notifier, and no warning", func(t *testing.T, c NotifierCase) {
			n := c.Channels.Notifier(c.Addr)
			if n == nil || n.Name() == "" {
				t.Errorf("%q names no Notifier with a name: %v", c.Addr, n)
			}
			if w := c.Channels.Warning(c.Addr); w != "" {
				t.Errorf("%q warns %q", c.Addr, w)
			}
		}},
	})
}

// A ProcessesCase is a process table with one live pid, its start, and one
// pid no process holds.
type ProcessesCase struct {
	Processes spec.Processes
	Live      int
	LiveStart string
	Dead      int
}

// Processes checks spec.Processes: a dead pid is not alive, nor is a pid a
// later process took, and a tree is never made up for a pid that is gone.
func Processes(t *testing.T, factory func(*testing.T) ProcessesCase) {
	t.Helper()
	hold(t, factory, []promise[ProcessesCase]{
		{"a dead pid is not alive", func(t *testing.T, c ProcessesCase) {
			for _, start := range []string{"", c.LiveStart} {
				if got := c.Processes.Alive(c.Dead, start); got != spec.No {
					t.Errorf("Alive(%d, %q) = %v, want No", c.Dead, start, got)
				}
			}
		}},
		{"a live pid is alive, and not under another start", func(t *testing.T, c ProcessesCase) {
			if got := c.Processes.Alive(c.Live, c.LiveStart); got != spec.Yes {
				t.Errorf("Alive(%d, its start) = %v, want Yes", c.Live, got)
			}
			if got := c.Processes.Alive(c.Live, c.LiveStart+" later"); got != spec.No {
				t.Errorf("Alive(%d, another start) = %v, want No", c.Live, got)
			}
		}},
		{"the table holds the live pid, and its tree starts there", func(t *testing.T, c ProcessesCase) {
			table, err := c.Processes.ReadTable()
			if _, ok := table[c.Live]; err != nil || !ok {
				t.Errorf("ReadTable: %d processes, %v, want %d among them", len(table), err, c.Live)
			}
			tree, err := c.Processes.Tree(c.Live)
			if err != nil || len(tree) == 0 || tree[0].PID != c.Live {
				t.Errorf("Tree(%d) = %v, %v, want it first", c.Live, tree, err)
			}
		}},
		{"a dead pid has no tree", func(t *testing.T, c ProcessesCase) {
			if tree, _ := c.Processes.Tree(c.Dead); len(tree) > 0 {
				t.Errorf("Tree(%d) = %v, want none", c.Dead, tree)
			}
		}},
	})
}

// A GitCase is a Git and a folder whose worktree it cannot read.
type GitCase struct {
	Git        spec.Git
	Unreadable string
}

// Git checks spec.Git: a worktree it cannot read is an error with no count,
// and so unread, never clean (R3, R5); a repository it cannot read names no
// commit.
func Git(t *testing.T, factory func(*testing.T) GitCase) {
	t.Helper()
	hold(t, factory, []promise[GitCase]{
		{"an unreadable worktree is unread", func(t *testing.T, c GitCase) {
			w, err := c.Git.Status(context.Background(), c.Unreadable)
			if err == nil || w.Dirty != nil || w.Unpushed != nil || w.Clean() != spec.Unread {
				t.Errorf("Status(%q) = %+v, %v, want an error and no count", c.Unreadable, w, err)
			}
		}},
		{"an unreadable repository names no commit", func(t *testing.T, c GitCase) {
			t.Helper()
			lc, err := c.Git.LastCommit(t.Context(), c.Unreadable, []string{"skein.toml"})
			if err == nil || lc.SHA != "" || lc.Clean != spec.Unread {
				t.Errorf("LastCommit(%q) = %+v, %v, want an error and no commit", c.Unreadable, lc, err)
			}
		}},
	})
}

// A ForgeCase is a Forge that cannot reach its forge, and what to ask it.
type ForgeCase struct {
	Forge        spec.Forge
	Repo, Branch string // owner/name, and a branch of it
	Ticket, PR   string // owner/name#1, an issue and a pull request
}

// Forge checks spec.Forge: a forge it cannot reach is an error, never an
// empty answer, an empty list (no open pull request among them) or a
// protection that requires nothing.
func Forge(t *testing.T, factory func(*testing.T) ForgeCase) {
	t.Helper()
	hold(t, factory, []promise[ForgeCase]{
		{"an unreachable forge is an error, never an empty answer", func(t *testing.T, c ForgeCase) {
			ctx := context.Background()
			state, err := c.Forge.State(ctx, c.Ticket)
			if err == nil {
				t.Errorf("State = %q and no error", state)
			}
			branch, err := c.Forge.DefaultBranch(ctx, c.Repo)
			if err == nil {
				t.Errorf("DefaultBranch = %q and no error", branch)
			}
			reviews, err := c.Forge.Reviews(ctx, c.PR)
			if err == nil {
				t.Errorf("Reviews = %v and no error", reviews)
			}
			checks, err := c.Forge.Checks(ctx, c.Repo, c.Branch)
			if err == nil {
				t.Errorf("Checks = %v and no error", checks)
			}
			pulls, err := c.Forge.Pulls(ctx, c.Repo)
			if err == nil {
				t.Errorf("Pulls = %v and no error", pulls)
			}
			runs, err := c.Forge.Runs(ctx, c.Repo, time.Time{})
			if err == nil {
				t.Errorf("Runs = %v and no error", runs)
			}
			r, err := c.Forge.Run(ctx, c.Repo, "1")
			if err == nil {
				t.Errorf("Run = %v and no error", r)
			}
			l, err := c.Forge.RunLog(ctx, c.Repo, "docs/runs/2026-12-09.md", "")
			if err == nil {
				t.Errorf("RunLog of an unreachable forge is %+v and no error", l)
			}
			commit, err := c.Forge.PutRunLog(ctx, spec.RunLogPut{Repo: c.Repo, Runs: "docs/runs", File: "docs/runs/2026-12-09.md", Text: "x\n", Message: "runs"})
			if err == nil {
				t.Errorf("PutRunLog to an unreachable forge made %q and no error", commit)
			}
			p, err := c.Forge.Protection(ctx, c.Repo, c.Branch)
			if err == nil && p.Unread == "" {
				t.Errorf("Protection = %+v and no error, nothing unread", p)
			}
		}},
	})
}

// A ServiceCase is a Service, a label it holds no unit of, and a unit path
// with no file.
type ServiceCase struct {
	Service spec.Service
	Label   string
	Missing string
}

// Service checks spec.Service: a unit file that is not there names no
// program, and a label the host holds nothing of is not installed and is
// neither started nor restarted.
func Service(t *testing.T, factory func(*testing.T) ServiceCase) {
	t.Helper()
	hold(t, factory, []promise[ServiceCase]{
		{"a missing unit names no program", func(t *testing.T, c ServiceCase) {
			t.Helper()
			if prog, err := c.Service.UnitProgram(c.Missing); err == nil {
				t.Errorf("UnitProgram(%q) = %q and no error", c.Missing, prog)
			}
		}},
		{"a label nothing holds is not installed, and not run", func(t *testing.T, c ServiceCase) {
			t.Helper()
			ctx := context.Background()
			if job, err := c.Service.State(ctx, c.Label); err != nil || job != (spec.ServiceJob{}) {
				t.Errorf("State(%q) = %+v, %v, want nothing", c.Label, job, err)
			}
			for name, run := range map[string]func(context.Context, string) error{"Restart": c.Service.Restart, "Start": c.Service.Start} {
				if err := run(ctx, c.Label); err == nil {
					t.Errorf("%s(%q) ran a label nothing holds", name, c.Label)
				}
			}
		}},
	})
}
