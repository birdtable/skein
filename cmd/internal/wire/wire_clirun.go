package wire

import "github.com/birdtable/skein/internal/facts/clirun"

func wireClirun() {
	clirun.Wire(machineEvents)
}
