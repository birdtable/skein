package spec

import (
	"context"
	"time"
)

// A HostWaiting is one start of an applied round as the Host's queue reads
// it: Started, or not carried out, waiting for WaitsFor (one of WaitsFor*)
// with Reason. An empty WaitsFor is a start held back for something this
// machine does not wait on.
type HostWaiting struct {
	Agent    string
	WaitsFor string
	Reason   string
	Started  bool
}

// A HostRound is the starts of Project that a round on Machine applied at At.
// Whole is a round that read all it reads, so an agent it does not name has
// no start left: it was withdrawn.
type HostRound struct {
	Project string
	Machine string
	At      time.Time
	Whole   bool
	Starts  []HostWaiting
}

// A HostHolder keeps the starts a Host holds, in q, as r left them.
type HostHolder func(ctx context.Context, q EngineHostQueue, r HostRound) error
