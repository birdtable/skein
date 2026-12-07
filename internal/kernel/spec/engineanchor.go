package spec

import (
	"context"
	"time"
)

// A fleet's anchors, on skein-engine's socket. GET EngineAnchorStatePath and
// GET EngineAnchorsPath take the query fleet, a project, and machine, one
// machine's name; POST EngineAnchorPath writes one row.
const (
	EngineAnchorStatePath = "/anchor/state"
	EngineAnchorsPath     = "/anchors"
	EngineAnchorPath      = "/anchor"
)

// EngineAnchorRow is an AnchorRow as the socket carries it.
type EngineAnchorRow struct {
	Machine string    `json:"machine"`
	At      time.Time `json:"at"`
	Seq     uint64    `json:"seq"`
	Hash    string    `json:"hash"`
	Kind    string    `json:"kind"`
	Receipt string    `json:"receipt,omitempty"`
	Reason  string    `json:"reason,omitempty"`
}

// Row is m's anchors row.
func (m EngineAnchorRow) Row() AnchorRow {
	return AnchorRow{Machine: m.Machine, At: m.At, Head: Head{Seq: m.Seq, Hash: m.Hash}, Kind: m.Kind, Receipt: m.Receipt, Reason: m.Reason}
}

// AnchorMessage is r as the socket carries it.
func AnchorMessage(r AnchorRow) EngineAnchorRow {
	return EngineAnchorRow{Machine: r.Machine, At: r.At, Seq: r.Head.Seq, Hash: r.Head.Hash, Kind: r.Kind, Receipt: r.Receipt, Reason: r.Reason}
}

// EngineAnchor writes one anchors row into the fleet of its project.
type EngineAnchor struct {
	Contract int             `json:"contract"`
	Project  string          `json:"project"`
	Anchor   EngineAnchorRow `json:"anchor"`
}

// EngineAnchorState answers a machine's chain head, Seq 0 where the chain is
// empty, and its newest anchors row, left out where it has none.
type EngineAnchorState struct {
	Contract int              `json:"contract"`
	Seq      uint64           `json:"seq"`
	Hash     string           `json:"hash,omitempty"`
	Last     *EngineAnchorRow `json:"last,omitempty"`
}

// EngineAnchorList answers a machine's anchors and gaps, oldest first.
type EngineAnchorList struct {
	Contract int               `json:"contract"`
	Anchors  []EngineAnchorRow `json:"anchors"`
}

// EngineAnchors are a fleet's anchors as skein-engine's socket reads and
// writes them: a worker's round reads the state and writes a row, and skein
// verify lists them. A socket that does not answer is ErrEngineDown, and a
// row the record refuses is ErrRefusedRow.
type EngineAnchors interface { //nolint:iface // port: the engine's client implements it, and the worker and the commands call it, outside this package
	AnchorState(ctx context.Context, project, machine string) (AnchorState, error)
	PutAnchor(ctx context.Context, project string, row AnchorRow) error
	Anchors(ctx context.Context, project, machine string) ([]AnchorRow, error)
}
