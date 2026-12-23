package wire

// The Orca launcher, recorded.

import (
	"github.com/birdtable/skein/internal/adapters/launcher/orca"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireOrca() {
	var own spec.Launchers
	if err := orca.Register(&own); err != nil {
		panic(err)
	}
	wireLaunchers(&own)
}
