package main

// The Engine's host half: its list of fleets in skein's state folder, and
// a worker per fleet, each a process of its own.

import (
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.Engine = spec.Engine{List: worker.At, Host: hosting.One, Hold: hosting.Hold, Room: hosting.Room}
}
