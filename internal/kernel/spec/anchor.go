package spec

import (
	"context"
	"time"
)

// An Anchor fixes a head outside the machine that wrote it:
// an RFC 3161 time stamp, a write-once store, the server. The Store
// contract suite (internal/kernel/spec/contract's Anchor) holds it; an
// adapter returns ErrNotYet.
type Anchor interface {
	// Anchor fixes head and returns the receipt that proves it.
	Anchor(ctx context.Context, head Head) (Receipt, error)
	// Verify is nil when r is a receipt this anchor gave for head, and an
	// error when it was given for another head or has been changed since.
	// It must not dial: it checks r from what r holds and what the adapter
	// was built with (a time stamp's certificate chain, a server's key), so
	// a receipt verifies offline, and under a context that has ended.
	Verify(ctx context.Context, head Head, r Receipt) error
}

// A Receipt is what an anchor hands back for a head: who anchored it, when
// they say so, and the proof as they gave it, unparsed.
type Receipt struct {
	Head   Head
	Anchor string
	At     time.Time
	Proof  []byte
}
