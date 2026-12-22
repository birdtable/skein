package engineclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineHook = Client{}

// AskHook puts ask to the engine and returns its answer. The call lasts as
// long as ctx's deadline allows, and Timeout where ctx has none. An answer
// of another contract, or one that is no answer, is an error, and a
// question the engine says is not its own is spec.ErrEngineNotAsked. A
// call that ends at its deadline is spec.ErrEngineSlow while the engine's
// lock is held, and down while nothing holds it (slowOrDown).
// A socket that takes no call while the lock is held is
// spec.ErrEngineRestarting (downOrRestarting).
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
	code, err := c.exchange(ctx, http.MethodPost, spec.HookAskPath, body, wait, map[int]any{http.StatusOK: &a})
	switch {
	case code == http.StatusNotFound:
		return spec.HookAnswer{}, fmt.Errorf("%w: %w", spec.ErrEngineNotAsked, err)
	case errors.Is(err, context.DeadlineExceeded):
		return spec.HookAnswer{}, c.slowOrDown(err)
	case errors.Is(err, spec.ErrEngineDown):
		return spec.HookAnswer{}, c.downOrRestarting(err)
	case err != nil:
		return spec.HookAnswer{}, err
	}
	if err := contract(a.Contract); err != nil {
		return spec.HookAnswer{}, err
	}
	return a, a.Check()
}

// slowOrDown is err, a call that ended at its deadline, named by whether the
// engine was up: the kernel's lock says so, not the time the answer took. A
// dial that is not a Proven one leaves err as it is, and a lock that could
// not be read adds why: either says neither.
func (c Client) slowOrDown(err error) error {
	p, ok := c.dial.(Proven)
	if !ok || p.Lock == "" {
		return err
	}
	h, held, perr := lock.Probe(p.Lock, p.Lock+".note")
	if perr != nil {
		return fmt.Errorf("%w, and its lock could not be read: %w", err, perr)
	}
	if held {
		return fmt.Errorf("%w (its lock is held by process %d): %w", spec.ErrEngineSlow, h.By, err)
	}
	return p.unheld(fmt.Errorf("%w: nothing holds its lock %s: %w", spec.ErrEngineDown, p.Lock, err))
}

// downOrRestarting is err, a socket that took no call, named by the engine's
// lock: an engine that holds it is starting (it takes the lock, opens its
// databases, then listens) or stopping (it closes its socket, ends its
// workers and closes its databases, then lets go), so it is
// spec.ErrEngineRestarting. A lock nobody holds is unheld's to name. A socket
// not shown to be the engine's, a dial that is not a Proven one, and a lock
// that could not be read leave err as it is: down.
func (c Client) downOrRestarting(err error) error {
	p, ok := c.dial.(Proven)
	if !ok || p.Lock == "" || errors.Is(err, ErrNotTheEngine) {
		return err
	}
	h, held, perr := lock.Probe(p.Lock, p.Lock+".note")
	switch {
	case perr != nil:
		return err
	case !held:
		return p.unheld(err)
	}
	return fmt.Errorf("%w (its lock is held by process %d, and its socket takes no call): %w", spec.ErrEngineRestarting, h.By, err)
}

// unheld is down, an engine whose lock nobody holds: spec.ErrEngineRestarting
// while the mark of a planned restart is fresh, and down as it is otherwise.
func (p Proven) unheld(down error) error {
	if (Traces{Dir: filepath.Join(filepath.Dir(p.Lock), spec.EngineSocketFolder)}).Restarting(time.Now()) {
		return fmt.Errorf("%w (it was stopped to be started again): %w", spec.ErrEngineRestarting, down)
	}
	return down
}
