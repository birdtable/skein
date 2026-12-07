package cmd

import (
	"sync"

	"github.com/birdtable/skein/internal/adapters/notice/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// testNotices are this package's tests' notices, one fake per state
// folder, as skein-engine keeps them per user.
var testNotices sync.Map //nolint:gochecknoglobals // the tests' engine, as cmd/skein wires the binary's

func init() { //nolint:gochecknoinits // the tests' wiring of EngineNotices, as cmd/skein's init is the binary's
	EngineNotices = func(state string) spec.Notices {
		v, _ := testNotices.LoadOrStore(state, fake.New())
		return v.(spec.Notices) //nolint:forcetypeassert // only fakes are stored
	}
}
