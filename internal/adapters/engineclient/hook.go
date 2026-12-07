package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineHook = Client{}

// AskHook puts ask to the engine and returns its answer. The call lasts as
// long as ctx's deadline allows, and Timeout where ctx has none. An answer
// of another contract, or one that is no answer, is an error.
func (c Client) AskHook(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	body, err := json.Marshal(ask)
	if err != nil {
		return spec.HookAnswer{}, err
	}
	var wait time.Duration
	if by, ok := ctx.Deadline(); ok {
		wait = max(time.Until(by)-Timeout, 0)
	}
	var a spec.HookAnswer
	if _, err := c.exchange(ctx, http.MethodPost, spec.HookAskPath, body, wait, map[int]any{http.StatusOK: &a}); err != nil {
		return spec.HookAnswer{}, err
	}
	if err := contract(a.Contract); err != nil {
		return spec.HookAnswer{}, err
	}
	return a, a.Check()
}
