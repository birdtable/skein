package main

// A project's phase, which the view's reader asks for through
// spec.PhaseSeer.

import "github.com/birdtable/skein/internal/phase"

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	phase.Wire()
}
