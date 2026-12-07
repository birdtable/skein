package main

// An agent's binding, which the view's reader asks for through
// spec.BindingRead.

import "github.com/birdtable/skein/internal/app/bound"

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	bound.Wire()
}
