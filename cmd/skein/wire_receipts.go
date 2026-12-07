package main

// The folder an anchor's receipts are kept in.

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/anchor/receipts"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	anchoring.Keep = func(folder string) func(context.Context, spec.Receipt) (string, error) {
		return receipts.Folder(folder).Keep
	}
}
