package main

// hatch, which arms a repo's main clone with its hooks from origin's
// default branch and reads whether a push runs them (#3482).

import (
	"github.com/birdtable/skein/internal/adapters/hatch"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	a, err := edges.WrapArmer(hatch.Armer{}, recorder, edges.ArmerLink())
	if err != nil {
		panic(err)
	}
	spec.Wired.SetArmer(a)
}
