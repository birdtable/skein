package door

// The call a hook puts its question on. Its body holds the runtime's whole
// payload, so it has a limit of its own.

import (
	"context"
	"errors"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxAsk is the most bytes a hook's question may hold: the runtime's
// payload as base64, and the caller.
const maxAsk = 8 << 20

// ErrHooksOwn is a question the engine does not answer (404): a hook that
// asked it refuses a tool call.
var ErrHooksOwn = errors.New("the engine does not answer this question")

// A Decider answers a hook's question for the fleet its caller names, with
// the record of the answer written before it returns. A Keeper that is one
// answers spec.HookAskPath.
type Decider interface {
	Decide(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error)
}

// A toolWaiter says whether a hook's question is being answered now. A Keeper
// that is one answers spec.EngineToolWaitingPath.
type toolWaiter interface{ ToolWaiting() bool }

func hookRoute(mux *http.ServeMux, k Keeper) {
	if a, ok := k.(toolWaiter); ok {
		mux.HandleFunc("GET "+spec.EngineToolWaitingPath, func(w http.ResponseWriter, _ *http.Request) {
			answer(w, http.StatusOK, spec.EngineToolWaiting{Contract: spec.DoorVersion, Waiting: a.ToolWaiting()})
		})
	}
	d, ok := k.(Decider)
	if !ok {
		return
	}
	mux.HandleFunc("POST "+spec.HookAskPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.HookAsk
		if !readUpTo(w, r, maxAsk, &m, &m.Contract) {
			return
		}
		a, err := d.Decide(r.Context(), m)
		switch {
		case errors.Is(err, ErrHooksOwn):
			refuse(w, http.StatusNotFound, err)
		case err != nil:
			refused(w, err)
		default:
			answer(w, http.StatusOK, a)
		}
	})
}
