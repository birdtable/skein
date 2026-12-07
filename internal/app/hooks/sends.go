package hooks

import (
	"github.com/birdtable/skein/internal/facts/sentlog"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// SendsUnder is the count of the messages sent that the machine keeps under d.
func SendsUnder(d paths.Dirs) spec.SendLog { return sentlog.Log{Dirs: d} }
