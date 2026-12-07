package waitfor

import (
	"github.com/birdtable/skein/internal/facts/waits"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// RecordUnder is the record of waits the machine keeps under d.
func RecordUnder(d paths.Dirs) spec.WaitRecord { return waits.Record{Dirs: d} }
