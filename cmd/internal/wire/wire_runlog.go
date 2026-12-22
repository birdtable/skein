package wire

// What the morning report reads of the E2E verdicts: runlog's parser, handed in, so
// the report never imports the facts store.

import (
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireRunlog() {
	spec.RegisterVerdicts(runlog.Reader)
}
