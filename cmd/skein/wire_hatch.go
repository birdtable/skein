package main

// hatch, which arms a repo's main clone with its hooks from origin's
// default branch and reads whether a push runs them, its answers kept per
// commit of that branch, so a round of the Engine's worker runs hatch only
// when the branch moved.

import (
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/hatch"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	a, err := edges.WrapArmer(hatch.Armer{}, recorder, edges.ArmerLink())
	if err != nil {
		panic(err)
	}
	d, _ := readDirs() //nolint:errcheck // a home not read reads no global config
	spec.Wired.SetArmer(lifecycle.KeepArmed(a, gitread.ArmReads{Home: d.Home}))
}
