package main

import "github.com/birdtable/skein/internal/facts/clirun"

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	clirun.Wire(machineEvents)
}
