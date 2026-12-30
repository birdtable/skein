package wire

// The time stamp service a roster's [record] anchor may name, each send
// recorded.

import (
	"github.com/birdtable/skein/internal/adapters/anchor/tsa"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireTSA() {
	anchoring.Anchors[roster.AnchorService] = func(to, _ string) (spec.Anchor, error) {
		return edges.WrapAnchor(func() (spec.Anchor, error) {
			a, err := tsa.New(tsa.Config{URL: to})
			if err != nil {
				return nil, err
			}
			return a, nil
		}, recorder, edges.Link{Adapter: "anchor/tsa", Direction: "out, network", Protocol: "RFC 3161 over HTTP or HTTPS",
			R9: "open: a send that fails is a gap row, and the ledger goes on"}, to)
	}
}
