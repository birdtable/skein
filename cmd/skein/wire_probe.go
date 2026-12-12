package main

import (
	"github.com/birdtable/skein/internal/adapters/probe"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.ProbeRun = edges.WrapProbe(probe.Runner{}.RunProbe, recorder)
}
