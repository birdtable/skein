package guard

import "github.com/birdtable/skein/internal/domain/guard/contract"

// The contract's two shapes under the names the surface has always called them
// by, so the command tree reaches them through guard and its call baseline
// (testdata/surface-calls-baseline/<file>.txt) only goes down. They are the contract's
// types, not copies of them.
type (
	// Start is contract.Start.
	Start = contract.Start
	// Fleet is contract.Fleet.
	Fleet = contract.Fleet
)
