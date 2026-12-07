package main

// The machine's registry of projects, which the Orchestrator's code reads
// through spec.ProjectRosters: who another project's agent answers to.

import "github.com/birdtable/skein/internal/registry"

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	registry.Wire()
}
