package spec

import "context"

// EngineHook puts one hook event to skein-engine and returns its answer,
// within ctx. A socket that does not answer is ErrEngineDown; any error
// means the engine gave no answer the hook may use.
type EngineHook interface { //nolint:iface // port: the engine's client implements it and the hook calls it, outside this package
	AskHook(ctx context.Context, ask HookAsk) (HookAnswer, error)
}
