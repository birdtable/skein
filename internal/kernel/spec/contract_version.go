package spec

import "strconv"

// ContractVersion is skein's hook and brief contract version: bumped by any
// change to what `skein hook claude` reads or writes, or
// to the brief's shape. The launch hands it to the session as SKEIN_CONTRACT
// and the brief carries it; a hook of another version refuses the event.
// It is 2 since the brief drops what does not fit its cap and says what it
// dropped and why (brief.Contract says what each version changed).
const ContractVersion = 2

// DoorVersion is the door's own number: every message skein-engine's socket
// takes and gives carries it, the engine refuses an ask of another and the
// client an answer of another. It moves apart from ContractVersion, so a new
// door refuses no hook event of a session briefed before it. Each message's
// shape is pinned in testdata/door, and door_numbers.txt holds one line per
// number with the digest of those files: a changed message lands with a new
// line and doorPinned raised to it. It is doorPinned in every build skein
// ships; only a test's build gives it another (doorBuilt).
var DoorVersion = doorNumber(doorBuilt) //nolint:gochecknoglobals // doorPinned, or a test build's number, read once as the program starts

// doorPinned is the door's number as door_numbers.txt's last line has it.
const doorPinned = 21

// doorBuilt is empty in every build skein ships. A test that runs a skein
// and a skein-engine of two door numbers links one of them with
// -X github.com/birdtable/skein/internal/kernel/spec.doorBuilt=<n>, the one
// thing a release that raises the door changes on the socket.
var doorBuilt string //nolint:gochecknoglobals // set only at link time, by a test's build

// doorNumber is built read as a number above 0, and doorPinned for anything else.
func doorNumber(built string) int {
	if n, err := strconv.Atoi(built); err == nil && n > 0 {
		return n
	}
	return doorPinned
}
