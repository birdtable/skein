package spec

import (
	"context"
	"time"
)

// The read of each session's last hook event from skein-engine's rows.

// EngineLastHooksPath is the read's path.
const EngineLastHooksPath = "/last-hooks"

// LastHooksAsk asks for the last event of Kinds of each session of the fleet
// Project, from From to To, inclusive, and whether one of After's kinds came
// later in the session by To. Turns are the kinds that start or end a turn:
// each row says the last of them too, so a turn's end stays read after a
// later event of Kinds that ends no turn. Sessions narrows it, every
// session when empty.
type LastHooksAsk struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Sessions []string  `json:"sessions,omitempty"`
	Kinds    []string  `json:"kinds"`
	After    []string  `json:"after"`
	Turns    []string  `json:"turns,omitempty"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// A LastHook is a session's last hook event: Why is an attention's, and Call
// what a permission prompt asks for, where its line kept it. Turn is the
// kind of the session's last event of the ask's Turns, TurnAt when it came,
// TurnWhy why it failed where it did, and Background the background tasks it said still run, the runtime's own
// count, 0 where it said none. Tool is when its last tool event came, zero
// for none; a row with only that has no Kind and no At. Refused is the
// refused call the turn event says the turn ended on, nil for none.
type LastHook struct {
	Session    string       `json:"session"`
	Agent      string       `json:"agent"`
	Kind       string       `json:"kind"`
	Why        string       `json:"why,omitempty"`
	Call       string       `json:"call,omitempty"`
	At         time.Time    `json:"at"`
	After      bool         `json:"after,omitempty"`
	Tool       time.Time    `json:"tool,omitzero"`
	Turn       string       `json:"turn,omitempty"`
	TurnAt     time.Time    `json:"turn_at,omitzero"`
	TurnWhy    string       `json:"turn_why,omitempty"`
	Background int          `json:"background,omitempty"`
	Refused    *RefusedCall `json:"refused,omitempty"`
}

// EngineLastHookRows answers it, a session's row each.
type EngineLastHookRows struct {
	Contract int        `json:"contract"`
	Hooks    []LastHook `json:"hooks"`
}

// LastHookRows reads a fleet's last hook events from its rows.
type LastHookRows interface { //nolint:iface // port: the store implements it and the door calls it, outside this package
	LastHooks(ctx context.Context, q LastHooksAsk) ([]LastHook, error)
}

// EngineLastHooks is the same read through skein-engine's socket, part of
// EngineReads: a socket
// that does not answer is ErrEngineDown, a fleet it does not own
// ErrEngineNotOwned.
type EngineLastHooks interface { //nolint:iface // port: the engine's client implements it and status calls it, outside this package
	LastHooks(ctx context.Context, q LastHooksAsk) ([]LastHook, error)
}
