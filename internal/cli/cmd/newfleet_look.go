package cmd

// What the app's New fleet reads of the folder and of this computer. Each is a
// read that starts programs, so the app runs it beside its screens; one that
// failed is unread, never none (R5).

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// repoAt is the git repo dir is in.
func repoAt(ctx context.Context, dir string) initfleet.Repo {
	ctx, cancel := context.WithTimeout(ctx, versionWait)
	defer cancel()
	top, err := gitread.Toplevel(ctx, dir)
	switch {
	case errors.Is(err, gitread.ErrNotARepo):
		return initfleet.Repo{Is: spec.No}
	case err != nil:
		return initfleet.Repo{}
	}
	r := initfleet.Repo{Is: spec.Yes}
	if resolved(top) != resolved(dir) {
		r.Top = filepath.FromSlash(top)
	}
	r.Origin, err = gitread.Remote(ctx, dir)
	r.NoOrigin = errors.Is(err, fs.ErrNotExist)
	if st, err := gitread.Read(ctx, dir); err == nil {
		r.Branch, r.Changed = st.Branch, st.Dirty
	}
	return r
}

// commitsHere is the git a new fleet's one commit goes through: a person's key in
// the app reaches it, and no command does.
func commitsHere() *initfleet.Commits {
	return &initfleet.Commits{Agent: agentEnv(), Untouched: gitread.Untouched,
		State: func(ctx context.Context, dir string) (initfleet.RepoState, error) {
			c, err := gitread.ReadCommittable(ctx, dir)
			return initfleet.RepoState{Branch: c.Branch, Main: c.Main, Underway: c.Underway, Staged: c.Staged}, err
		},
		Make: func(ctx context.Context, dir string, files []string, message string) error {
			return GitWrite.Commit(ctx, workspace.FileCommit{Dir: dir, Files: files, Message: message, Head: func(ctx context.Context) (string, error) {
				c, err := gitread.ReadCommittable(ctx, dir)
				return c.Head, err
			}})
		}}
}

// OriginOf is the owner/name init's agents work in where no flag named one: the
// folder's origin, "" where none was read as one, which leaves init its stand-in.
func OriginOf(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, versionWait)
	defer cancel()
	repo, err := gitread.Remote(ctx, dir)
	if err != nil || !roster.IsRepo(repo) {
		return ""
	}
	return repo
}

// toolsHere are the agents' runtime, with whether its home is signed in, and
// each launcher that can say whether it is here.
func toolsHere(ctx context.Context, d paths.Dirs) (agent initfleet.Tool, launchers []initfleet.Tool) {
	rt := spec.Wired.Runtime("")
	agent = initfleet.Tool{Name: rt.Maker.Make(nil, nil, nil).Name(), Asked: true}
	if v, err := runtimeVersion(ctx, "")(); err == nil {
		agent.Here, agent.Version = spec.Yes, v
	} else if errors.Is(err, spec.ErrNotInstalled) {
		agent.Here = spec.No
	}
	if e, err := environ.From(ctx); err == nil && ReadLogin != nil {
		if h, err := rt.Homes.EnvHome(e, d.Home); err == nil {
			agent.Login = ReadLogin(h.Label, h.Dir, h.Default).Got
		}
	}
	for _, name := range spec.Wired.Names() {
		f, err := spec.Wired.Factory(name)
		if err != nil {
			continue
		}
		finder, ok := spec.RoleOf[spec.Finder](f(spec.LauncherOptions{Run: spec.Wired.Runner(name)}))
		if !ok {
			continue
		}
		got := finder.Find(ctx)
		launchers = append(launchers, initfleet.Tool{Name: got.Name, Here: got.Here, Version: got.Version})
	}
	return agent, launchers
}
