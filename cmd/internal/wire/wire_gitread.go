package wire

// Git's reads: a repository's root and its default branch, recorded,
// the repo hooks doctor and a start read through spec.HookReader, never
// run, on skein's own PATH where a roster sets none,
// and what decides the hooks hatch arms in a clone.

import (
	"context"
	"path/filepath"

	"github.com/birdtable/go-gitrun/gitenv"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/app/jobtake"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/view/read"
)

// refuseCheckout is the check wire_git.go's worktree add asks of the main
// clone first: a function, so it is there before any init.
func refuseCheckout(ctx context.Context, clone string) error {
	return gitread.RefuseCheckoutConfig(ctx, clone)
}

func wireGitread() {
	cmd.GitRead = edges.WrapGit(gitread.DefaultBranch{}, recorder)
	d, _ := readDirs() //nolint:errcheck // no folders read: nothing is kept
	home := ""         // none reads no global config
	if own, err := environ.Own(); err == nil {
		home, _ = gitenv.HomeOf(own.List()) //nolint:errcheck // the home is "" with every error
	}
	if d.Cache != "" {
		gitread.KeepIn(filepath.Join(d.Cache, "_machine", "git"), cmd.Build(program.Version, program.Commit).String()) // a command finds what the last one of its release read of a clone
	}
	spec.RegisterHooks(edges.WrapHooks(gitread.HookPort{Home: home, Path: program.Getenv("PATH")}, recorder))
	spec.Wired.SetHookReads(gitread.ArmReads{Home: home})
	observe.WirePhase(gitread.DefaultBranch{}) // a project's phase, read from its remote, as the view reads it
	read.Wired.Git, read.Wired.Branches = gitread.Read, gitread.DefaultBranch{}
	jobtake.CleanTree = edges.WrapCleanTree(gitread.CleanTree, recorder) // the tree a job's run proves a tier of
}
