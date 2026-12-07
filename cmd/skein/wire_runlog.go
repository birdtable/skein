package main

// What the morning report reads of the E2E verdicts (#3408): runlog's parser, handed in, so
// the report never imports the facts store.

import (
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the parser, one file per adapter (X-193)
	spec.RegisterVerdicts(runlog.Reader)
}
