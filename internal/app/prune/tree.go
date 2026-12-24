package prune

// A plan over a project's roster: its agents' folder in skein's state, how
// long its scratch is kept, and where an orphan worked, for the liveness
// the caller reads. The folder is the project's registered roster's (D19):
// a plan from any other roster with that project's name keeps all of it
//.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Deps are what a plan over a roster is handed.
type Deps struct {
	// Project is the roster's project, and Home its home as skein.toml
	// sets it ("" for skein's), under which an agent works. Roster is the
	// roster's file: where the registry holds another for Project, that
	// roster owns the folder, and nothing in it goes.
	Project, Home, Roster string
	// Registry is the projects on the machine, which say whose folder it is.
	Registry Registry
	// Dirs is skein's folders: the agents' folders in its state, and the
	// project's home under its data folder.
	Dirs paths.Dirs
	// After is how long scratch is kept untouched: [disk] scratch_days.
	After time.Duration
	// Alive is whether an agent's session runs, dir the folder it works
	// in, which names an agent the roster no longer does.
	Alive func(ctx context.Context, agent, dir string) (bool, string)
	// Named is whether the roster names an agent, or an instance of one of
	// its kinds.
	Named func(agent string) bool
	Git   spec.Git
	Now   time.Time
	// Weigh is a folder's weight (Options.Weigh); nil walks each fresh.
	Weigh Weigher
}

// ForRoster is the plan over every one of the roster's agents' folders.
func ForRoster(ctx context.Context, d Deps) ([]Item, error) { return forRoster(ctx, "", false, d) }

// ForRemoved is the plan over agent's folder as an orphan's: remove's, once
// the roster no longer names it.
func ForRemoved(ctx context.Context, agent string, d Deps) ([]Item, error) {
	return forRoster(ctx, agent, true, d)
}

// ForStopped is the plan over agent's folder alone, its scratch weighed as
// any roster agent's: a clean stop's.
func ForStopped(ctx context.Context, agent string, d Deps) ([]Item, error) {
	return forRoster(ctx, agent, false, d)
}

func forRoster(ctx context.Context, only string, gone bool, d Deps) ([]Item, error) {
	if d.Dirs.State == "" {
		return nil, errNoState
	}
	home, herr := d.Dirs.ProjectHome(d.Project, d.Home)
	items, err := Plan(ctx, Options{
		Agents: filepath.Join(d.Dirs.State, d.Project, "agents"), Named: d.Named, Only: only, Gone: gone, Git: d.Git, After: d.After, Now: d.Now, Weigh: d.Weigh,
		Live: func(ctx context.Context, agent string) (bool, string) {
			switch {
			case d.Alive == nil:
				return false, "no reader of what runs"
			case herr != nil:
				return false, "the fleet's home could not be named: " + herr.Error()
			}
			return d.Alive(ctx, agent, filepath.Join(home, "agents", agent))
		},
	})
	if why := notOurs(d); why != "" {
		for i := range items {
			items[i].Delete, items[i].Why = false, why
		}
	}
	return items, err // beside a plan ctx ended, what it had judged
}

// notOurs is why d's project's folder in skein's state is not d's roster's
// to prune: another roster is registered under the project's name, or the
// registry could not be read (R5); "" when it is d's, or no roster's.
func notOurs(d Deps) string {
	owner, err := Owner(d.Registry, d.Dirs, d.Project, d.Roster)
	switch {
	case err != nil:
		return fmt.Sprintf("whose %s's folder is could not be read, so it stays (R5): %v", d.Project, err)
	case owner != "":
		return fmt.Sprintf("%s's folder is the roster at %s's, registered under that name, not this roster's (%s), so it stays: remove or prune it from that roster", d.Project, owner, d.Roster)
	}
	return ""
}

// Owner is the roster file the registry holds for project when it is not
// roster: the roster that owns project's folders, which a cleanup from
// roster would delete. It is "" when roster is the registered one or no
// roster is registered under project. Both are read with their links
// followed, as the registry holds a file (D19); a roster not named is
// another's whenever one is registered.
func Owner(reg Registry, d paths.Dirs, project, roster string) (string, error) {
	file, ok, err := reg.Roster(d, project)
	if err != nil || !ok {
		return "", err
	}
	if roster != "" && Real(roster) == Real(file) {
		return "", nil
	}
	return file, nil
}

// Real is path absolute and with its links followed, as the registry holds
// a roster's file; path itself where it cannot be resolved.
func Real(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	return abs
}

// errNoState is Deps whose Dirs name no state folder: the home and
// XDG_STATE_HOME were not read.
var errNoState = errors.New("skein's state folder is not known")
