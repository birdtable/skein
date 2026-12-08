package main

// The view reads a past moment's state by the state table's rules, which it
// asks through contract.Rules and does not import: the entry hands it
// domain/state's.

import (
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/view/read"
)

func init() { //nolint:gochecknoinits // wires the view's state rules, one file per adapter's wiring
	read.StateRules = state.Rules{}
}
