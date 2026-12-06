// Package floor is the runtime's managed policy: the
// settings a runtime takes from the machine's managed file before any of
// its own, which a project or a person cannot lower. A runtime that keeps
// one is a Floorer, beside the Runtime port as a Claimer or a Truster is:
// Floor writes the file, and CheckFloor reads it and says whether it is
// present as written, absent, or different, with both digests. A runtime
// without a managed file is no Floorer, and the floor is left to a person.
package floor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// Values are what the floor holds a runtime to: hooks run only from the
// managed file; the runtime's bypass of its own permissions stays off
// unless the roster turns it on; and its telemetry setting is locked where
// the managed file puts it.
type Values struct {
	ManagedHooksOnly bool
	AllowBypass      bool
	TelemetryLocked  bool
}

// A State is what CheckFloor found of the managed file.
type State string

// The states of a managed file.
const (
	// Present is the file as Floor would write it for the values.
	Present State = "present"
	// Absent is no managed file at all.
	Absent State = "absent"
	// Different is a file whose bytes are not what Floor would write.
	Different State = "different"
)

// Written is where Floor wrote the managed file and the digest of what it
// wrote.
type Written struct {
	Path, Digest string
}

// A Check is what CheckFloor found: the state, the file it read, the digest
// Floor would write (Want) and the digest of what is there (Got, "" when it
// is absent).
type Check struct {
	State     State
	Path      string
	Want, Got string
}

// A Floorer is a runtime that keeps a managed policy file and can write and
// check it.
type Floorer interface { //nolint:iface // arch.ports.10: a port's optional interface, implemented and asserted by the runtime's adapter, as spec's Claimer is
	Floor(ctx context.Context, v Values) (Written, error)
	CheckFloor(ctx context.Context, v Values) (Check, error)
}

// Digest is the managed file's digest: sha256 of its bytes, so a change of
// one byte is a change, whatever the file's length.
func Digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Compare is a Check of the file at path, against want, the bytes Floor
// writes for the values: absent where found is false, present where got's
// digest is want's, and different, with both digests, where it is not.
func Compare(path string, want, got []byte, found bool) Check {
	c := Check{Path: path, Want: Digest(want)}
	if !found {
		c.State = Absent
		return c
	}
	c.Got = Digest(got)
	if c.Got == c.Want {
		c.State = Present
	} else {
		c.State = Different
	}
	return c
}
