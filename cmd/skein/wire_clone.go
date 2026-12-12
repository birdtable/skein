package main

// The copy-on-write cloner a repo's setup step clones its warm install
// through: one that clones nothing, until platform's module fills the
// port (register G-641).

import (
	"github.com/birdtable/skein/internal/adapters/clone"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	spec.Wired.SetCloner(clone.None{})
}
