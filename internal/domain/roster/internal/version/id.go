package version

import (
	"crypto/sha256"
	"encoding/hex"
)

// IDLen is the length of a version id in hex characters.
const IDLen = 16

// ID is the configuration version's id: the first 16 hex characters of the
// sha256 of its parts' canonical form.
func ID(in Inputs) string {
	sum := sha256.Sum256(Canonical(Parts(in)))
	return hex.EncodeToString(sum[:])[:IDLen]
}
