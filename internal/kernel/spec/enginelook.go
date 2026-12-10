package spec

import "context"

// EngineLook is what `skein engine` reads of a running Engine: its own run,
// each fleet's keeping state and its background jobs, all from its socket. A socket that does
// not answer is ErrEngineDown.
type EngineLook interface { //nolint:iface // port: the engine's client implements it and the command calls it, outside this package
	OwnRunRead
	JobsRead
	// Keeping is each fleet the Engine keeps, with its state (keeping.go).
	Keeping(ctx context.Context) ([]Keeping, error)
}
