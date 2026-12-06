package main

// Git's one write, the clone a start needs, and the worktree add, refused
// when the main clone's own config names a program a checkout would run
// (refuseCheckout, gitread's, wired in wire_gitread.go), recorded
//.

import (
	"github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	w, err := edges.WrapGitWrite(git.Writer{Refuse: refuseCheckout}, recorder, edges.GitWriteLink())
	if err != nil {
		panic(err)
	}
	cmd.GitWrite = w
}
