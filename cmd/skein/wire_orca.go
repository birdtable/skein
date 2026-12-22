package main

// The Orca launcher, recorded.

import (
	"github.com/birdtable/skein/internal/adapters/launcher/orca"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	var own spec.Launchers
	if err := orca.Register(&own); err != nil {
		panic(err)
	}
	wireLaunchers(&own)
}
