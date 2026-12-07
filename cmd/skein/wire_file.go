package main

// The folder a roster's [record] anchor may name, each receipt written to
// it once and each write recorded.

import (
	"github.com/birdtable/skein/internal/adapters/anchor/file"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	anchoring.Anchors[formation.AnchorFolder] = func(to, name string) (spec.Anchor, error) {
		return edges.WrapAnchor(func() (spec.Anchor, error) { return file.Anchor{Dir: to, Machine: name}, nil },
			recorder, edges.Link{Adapter: "anchor/file", Direction: "local files", Protocol: "one file a receipt",
				R9: "open: a write that fails is a gap row, and the ledger goes on"}, to)
	}
}
