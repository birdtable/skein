package cmd

// The clones and folders a roster needs that are not on this machine, kept
// together here: what fleet init prints for a person to make, and what fleet
// check warns of. No clone is made here: the start that needs one makes it.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// personSteps are the trust, adopted folders and add_dirs folders the
// roster needs that are not there: a person's to make. No git
// line is one: a missing clone is made by the first start that needs it,
// and an agent's worktree by its start.
func personSteps(ctx context.Context, t *roster.Tree) ([]string, int) {
	f := t.Formation
	var steps []string
	clones := map[string]string{}
	for _, a := range f.Agents {
		if a.Repo == "" || clones[a.Repo] != "" {
			continue
		}
		main, err := f.CloneDir(t.Dirs(), a.Repo)
		if err != nil {
			return nil, ending.As(ending.Failed, ui.Die("%s's clone: %v", a.Repo, err))
		}
		clones[a.Repo] = main
		if _, err := os.Stat(filepath.Join(main, ".git")); err != nil {
			steps = append(steps, f.CloneSteps(a.Repo, "trust it once: claude in "+main+", accept the dialog, then /exit", func() []string { return suggestClones(ctx, t.Dir(), a.Repo) })...)
		}
	}
	dirs, err := missingAddDirs(t)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("%v", err))
	}
	var makes []string
	for _, d := range dirs {
		// A repo's folder is cloned by the start that adds it.
		if d.repo == "" {
			makes = append(makes, "make "+d.path+" (add_dirs of "+strings.Join(d.agents, ", ")+")")
		}
	}
	for _, a := range f.Agents {
		dir, err := f.AgentDir(t.Dirs(), a)
		if err != nil {
			return nil, ending.As(ending.Failed, ui.Die("%s's folder: %v", a.Name, err))
		}
		// skein's own folder is made by the start that needs it; an
		// adopted dir is the person's, and skein makes nothing in its place.
		if _, err := os.Stat(dir); err == nil || a.Repo == "" || a.Dir == "" {
			continue
		}
		steps = append(steps, fmt.Sprintf("%s's dir %s is not there: the roster imports it, so skein makes nothing; make it, or drop dir and its start makes %s", a.Name, dir, branchOf(a)))
	}
	return append(steps, makes...), 0
}

// suggestClones are clones of repo setup can see from the fleet folder dir:
// dir itself, or a folder of the repo's name beside it, where its origin is
// repo. They are printed as suggestions only, never written or used until a
// person puts them in machine.toml's [clones].
func suggestClones(ctx context.Context, dir, repo string) []string {
	_, name, _ := strings.Cut(repo, "/")
	var out []string
	for _, c := range []string{dir, filepath.Join(filepath.Dir(dir), name)} {
		if slices.Contains(out, c) {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, ".git")); err != nil {
			continue
		}
		if got, err := gitread.Remote(ctx, c); err == nil && strings.EqualFold(got, repo) {
			out = append(out, c)
		}
	}
	return out
}

// addDir is a folder an agent's add_dirs names that is not there, and the
// agents that name it.
type addDir struct {
	path   string
	repo   string // owner/name when path is that repo's main clone
	agents []string
}

// folderAt is the repo whose main clone under home p is, "" for none, and
// whether p is there.
func folderAt(home, p string) (repo string, there bool) {
	repo = loop.CloneOf(home, p)
	probe := p
	if repo != "" {
		probe = filepath.Join(p, ".git")
	}
	_, err := os.Stat(probe)
	return repo, err == nil
}

// missingAddDirs are the add_dirs folders of the roster's agents that are
// not there, each once, in the order the roster first names them. A main
// clone is there once it holds .git, as an agent's repo's is.
func missingAddDirs(t *roster.Tree) ([]addDir, error) {
	f := t.Formation
	home, err := f.HomeDir(t.Dirs())
	if err != nil {
		return nil, err
	}
	var out []addDir
	at := map[string]int{} // path to its index in out, or -1 when it is there
	for _, a := range f.Agents {
		e, err := t.Resolve(a.Name)
		if err != nil {
			return nil, err
		}
		for _, d := range e.AddDirs {
			p, err := f.AddDir(t.Dirs(), d)
			if err != nil {
				return nil, fmt.Errorf("%s's add_dirs %s: %w", a.Name, d, err)
			}
			i, seen := at[p]
			if !seen {
				repo, there := folderAt(home, p)
				if there {
					at[p] = -1
					continue
				}
				i, at[p] = len(out), len(out)
				out = append(out, addDir{path: p, repo: repo})
			}
			if i >= 0 && !slices.Contains(out[i].agents, a.Name) {
				out[i].agents = append(out[i].agents, a.Name)
			}
		}
	}
	return out, nil
}
