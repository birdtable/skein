package spec

import (
	"context"
	"errors"
)

// ErrHeld is a Take of a slot another holder has: the start waits or is
// queued, and is never run past the lease.
var ErrHeld = errors.New("the slot is held")

// A Lease is a hold on one slot of the machine, taken before every start
// and released after every close. The lifecycle takes it;
// what keeps it (a flock today, a leases table later) fills it.
type Lease interface {
	// Take holds slot for holder. A slot another holder has is ErrHeld; a
	// slot holder already has is taken again without error.
	Take(ctx context.Context, slot, holder string) error
	// Release frees slot if holder has it. A release by anyone else, or of
	// a slot nobody has, frees nothing and is not an error.
	Release(ctx context.Context, slot, holder string) error
}
