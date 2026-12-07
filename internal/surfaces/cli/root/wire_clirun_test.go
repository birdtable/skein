package root

import "github.com/birdtable/skein/internal/facts/clirun"

func init() { //nolint:gochecknoinits // registers the adapter, as cmd/skein's wiring does
	clirun.Wire()
}
