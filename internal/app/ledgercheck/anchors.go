package ledgercheck

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Anchor is one anchors row of a chain: a head sent outside, and the
// receipt that came back or, for a gap, the reason none did. Holds is
// whether the chain still has that line with that hash.
type Anchor struct {
	Seq     uint64    `json:"seq"`
	Hash    string    `json:"hash"`
	At      time.Time `json:"at"`
	Kind    string    `json:"anchor_kind"`
	Receipt string    `json:"receipt_pointer,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Holds   bool      `json:"holds"`
}

// Anchored adds to each chain of r, which Summary made of chains, the
// anchors and gaps the Engine holds for its machine, and holds each to the
// chain: an anchor over a line the chain no longer has is what anchoring is
// there to show.
func Anchored(ctx context.Context, door spec.EngineAnchors, r Report, chains []Chain) error {
	for i, c := range chains {
		rows, err := door.Anchors(ctx, r.Project, c.Machine)
		if err != nil {
			return err
		}
		for _, a := range rows {
			r.Chains[i].Anchors = append(r.Chains[i].Anchors, Anchor{Seq: a.Head.Seq, Hash: a.Head.Hash, At: a.At,
				Kind: a.Kind, Receipt: a.Receipt, Reason: a.Reason, Holds: c.Hashes[a.Head.Seq] == a.Head.Hash})
		}
	}
	return nil
}
