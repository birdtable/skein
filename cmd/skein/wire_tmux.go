package main

// The tmux launcher, recorded, and the heavy-job host, which spec.Wired.HoldJob runs (#782).

import (
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	var own spec.Launchers
	if err := tmux.Register(&own); err != nil {
		panic(err)
	}
	wireLaunchers(&own)
}
