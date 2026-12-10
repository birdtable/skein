package spec

import (
	"context"
	"time"
)

// The Engine's own run, from its socket: since when it has been running,
// who started it, and how long it was down before. A person asks to know
// whether the Engine will come back at login: an Engine started by hand
// will not.

// EngineOwnRunPath is the read's path.
const EngineOwnRunPath = "/engine-run"

// EngineGap is a time the Engine was down: from the last time the run
// before this one was known up to this run's start, nothing done in it was
// recorded.
type EngineGap struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// EngineOwnRun answers the read: StartedAt, when this run began, and
// StartedBy, EngineStartedByService or EngineStartedByHand. AtLogin is
// whether the login service brings it back after a login: false for a run
// started by hand. Gap is the downtime before this run, nil for the first
// start the machine's database holds and where the Engine opened none.
type EngineOwnRun struct {
	Contract  int        `json:"contract"`
	StartedAt time.Time  `json:"started_at"`
	StartedBy string     `json:"started_by"`
	AtLogin   bool       `json:"at_login"`
	Gap       *EngineGap `json:"gap,omitempty"`
}

// OwnRunRead is the Engine's read of its own run from the machine's
// database. A socket that does not answer is ErrEngineDown.
type OwnRunRead interface { //nolint:iface // port: the Host implements it and the engine's client does, outside this package
	OwnRun(ctx context.Context) (EngineOwnRun, error)
}
