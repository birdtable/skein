package main

// Git's reads: a repository's root and its default branch (#771), recorded,
// the repo hooks doctor and a start read through spec.HookReader, never
// run (#415, #1792), on skein's own PATH where a roster sets none,
// and what decides the hooks hatch arms in a clone (#3482).

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/phase"
)

// refuseCheckout is the check wire_git.go's worktree add asks of the main
// clone first (#3518): a function, so it is there before any init.
func refuseCheckout(ctx context.Context, clone string) error {
	return gitread.RefuseCheckoutConfig(ctx, clone)
}

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.GitRead = edges.WrapGit(gitread.DefaultBranch{}, recorder)
	runlog.Wire(cmd.GitRead) // the run logs the view feeds the index, read from the default branch
	d, _ := readDirs()       //nolint:errcheck // a home not read reads no global config
	spec.RegisterHooks(edges.WrapHooks(gitread.HookPort{Home: d.Home, Path: getenv("PATH")}, recorder))
	spec.Wired.SetHookReads(gitread.ArmReads{Home: d.Home})
	phase.Wire() // a project's phase, read from its remote, as the view reads it
}
