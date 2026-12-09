// Package floor is a start's check of the policy floor (D7): where the
// roster turns floor on, the runtime's managed file is read before the
// session starts, and what is found becomes the version's floor part, a
// finding for the plan and a line for the brief. A floor that is missing,
// changed or unread never refuses the start: refusing is a regulated
// profile's, and here the start goes on and says what it found (R9).
package floor

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/domain/roster/contract"
	policy "github.com/birdtable/skein/internal/kernel/spec/floor"
)

// PartName is the name of the floor part: the runtime's managed file.
const PartName = "managed"

// A Part is the floor part of a start's configuration version, in the
// fields a config_parts row holds, which the start makes its version's
// part of: Kind is contract.FloorKind.
type Part struct {
	Kind, Name, Digest, ValueDigest, Mode string
}

// Unread is the state of a managed file that could not be read, or of a
// runtime that keeps none.
const Unread policy.State = "unread"

// A Found is what a start found of the floor. Part is the version's floor
// part, nil where the roster's floor is off: its Digest is the digest of
// the file that is there ("" where none is or it could not be read), its
// ValueDigest the digest the floor's values give, and its Mode the state, so
// a floor in force is one whose two digests are equal. Finding is the
// plan's line and Brief the brief's, both "" where the floor is in force.
type Found struct {
	Check   policy.Check
	Part    *Part
	Finding string
	Brief   string
}

// Start is the floor a start for on, the roster's floor, finds through rt,
// the runtime: nothing where on is false; the managed file's check where rt
// is a Floorer; and unread where rt keeps no managed file or the check
// fails. Its error is the start's refusal, and the floor refuses none: a
// floor that is missing, changed or unread is a Found with its finding, and
// the start goes on.
func Start(ctx context.Context, on bool, rt any, v policy.Values) (Found, error) {
	if !on {
		return Found{}, nil
	}
	f, ok := rt.(policy.Floorer)
	if !ok {
		return unread("the runtime keeps no managed file, so the floor is not in force"), nil
	}
	c, err := f.CheckFloor(ctx, v)
	if err != nil {
		return unread(fmt.Sprintf("the managed file could not be read (%v), so whether the floor is in force is unread", err)), nil
	}
	out := Found{Check: c, Part: &Part{Kind: contract.FloorKind, Name: PartName, Digest: c.Got, ValueDigest: c.Want, Mode: string(c.State)}}
	switch c.State {
	case policy.Present:
	case policy.Absent:
		out.Finding = fmt.Sprintf("floor: the managed file %s is not there, so the floor is dropped; the start goes on", c.Path)
		out.Brief = "The policy floor is dropped: the machine's managed file is not there, so its settings are not in force for this session."
	default:
		out.Finding = fmt.Sprintf("floor: the managed file %s is not the floor's (%s, the values give %s), so it was changed; the start goes on", c.Path, c.Got, c.Want)
		out.Brief = "The policy floor was changed: the machine's managed file is not the one the floor's values give, so its settings may not be in force for this session."
	}
	return out, nil
}

// unread is a Found whose managed file was not read, saying why: its part
// holds neither digest, as neither was read.
func unread(why string) Found {
	return Found{
		Check:   policy.Check{State: Unread},
		Part:    &Part{Kind: contract.FloorKind, Name: PartName, Mode: string(Unread)},
		Finding: "floor: " + why + "; the start goes on",
		Brief:   "The policy floor is unread: " + why + ".",
	}
}
