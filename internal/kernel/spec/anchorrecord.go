package spec

import (
	"context"
	"time"
)

// An AnchorRow is one row of the record's anchors table: a head of this
// machine's chain sent outside, and what came back. Exactly one of Receipt
// and Reason is set: Receipt points at the kept receipt, and Reason says
// why none came, which makes the row a gap.
type AnchorRow struct {
	Machine string
	At      time.Time
	Head    Head
	// Kind is the anchor_kind: which adapter was asked.
	Kind    string
	Receipt string
	Reason  string
}

// AnchorState is what a round of anchoring reads: the head of a machine's
// chain in a fleet's database, and its newest anchors row, nil where it has
// none.
type AnchorState struct {
	Head Head
	Last *AnchorRow
}

// An AnchorRecord is the fleet's database as a round of anchoring sees it.
type AnchorRecord interface { //nolint:iface // a port: database/store fills it and orchestrator/anchoring calls it, outside spec
	// AnchorState is machine's chain head and newest anchors row.
	AnchorState(ctx context.Context, machine string) (AnchorState, error)
	// PutAnchor writes one anchors row over a head the chain holds.
	PutAnchor(ctx context.Context, row AnchorRow) error
}
