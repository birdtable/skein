package contract

import "github.com/birdtable/skein/internal/kernel/spec/floor"

// FloorKind is the kind of the version's part a FloorPart is.
const FloorKind = "floor"

// A FloorPart is the floor a roster holds its runtimes to, as it goes into
// the roster's version as a part of kind floor: hooks only from the managed
// file and telemetry locked, always; the runtime's bypass of its own
// permissions only where the roster turns it on.
type FloorPart struct {
	Values floor.Values
}

// FloorOf is the floor of a roster that does, or does not, allow the
// runtime's bypass.
func FloorOf(allowBypass bool) FloorPart {
	return FloorPart{Values: floor.Values{ManagedHooksOnly: true, AllowBypass: allowBypass, TelemetryLocked: true}}
}
