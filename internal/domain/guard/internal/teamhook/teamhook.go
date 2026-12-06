// Package teamhook is the guard a team hook is (9.2, R9): a hook runs
// through the HookRunner port within its timeout, and its result becomes a
// verdict: allow, deny with the hook's reason, or unread. A closed hook
// that fails, times out, names no program or goes over its budget denies
// and says why. An open hook records unread and allows. Either way, exit 0
// allows and exit 2 denies with the hook's stdout.
package teamhook

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// DefaultTimeout bounds a hook that sets no timeout: a guard never waits
// on a hook without end.
const DefaultTimeout = 10 * time.Second

// A Hook is a team hook as the guard runs it: its name and program, and its
// bounds. The zero Open is closed, the safe side.
type Hook struct {
	Name string
	Argv []string
	// Open is whether a failure allows and records unread; closed denies.
	Open bool
	// Timeout is how long the hook may run, DefaultTimeout when 0.
	Timeout time.Duration
	Budget  Budget
}

// A Verdict is the guard's answer on one hook's run.
type Verdict struct {
	// Allow is whether the call goes ahead.
	Allow bool
	// Reason is the hook's stdout for its deny, or the cause of a failure.
	Reason string
	// Unread is an open hook's failure: the call goes ahead, and what the
	// hook would have said was not read (R9).
	Unread bool
	// Cut is an open hook's output cut to its token budget.
	Cut bool
}

// Run runs h on e through r within h's timeout and judges its result.
func Run(ctx context.Context, r hookrunner.Runner, h Hook, e spec.Event) Verdict {
	limit := h.Timeout
	if limit <= 0 {
		limit = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return Judge(h, r.Run(ctx, hookrunner.Hook{Name: h.Name, Argv: h.Argv}, e))
}

// Judge is the verdict on h's result: its budget first, then how it ended.
func Judge(h Hook, res hookrunner.Result) Verdict {
	cut := false
	if over := h.Budget.over(res); over != "" {
		if !h.Open || res.Elapsed > h.Budget.limit() {
			return failed(h, over)
		}
		res.Stdout, cut = h.Budget.cut(res.Stdout), true
	}
	v := ended(h, res)
	v.Cut = cut
	return v
}

// ended is the verdict on how a run ended, within its budget.
func ended(h Hook, res hookrunner.Result) Verdict {
	switch {
	case errors.Is(res.Err, context.DeadlineExceeded):
		return failed(h, "it timed out")
	case errors.Is(res.Err, hookrunner.ErrNoProgram):
		return failed(h, "it names no program")
	case res.Err != nil:
		return failed(h, res.Err.Error())
	case res.Exit == 0:
		return Verdict{Allow: true}
	case res.Exit == 2:
		return Verdict{Reason: fmt.Sprintf("hook %s: %s", h.Name, strings.TrimSpace(string(res.Stdout)))}
	}
	return failed(h, fmt.Sprintf("it exited %d", res.Exit))
}

// failed is h's run as a failure: a deny when h is closed, an unread allow
// when it is open, naming the hook and why.
func failed(h Hook, why string) Verdict {
	reason := fmt.Sprintf("hook %s: %s", h.Name, why)
	if h.Open {
		return Verdict{Allow: true, Unread: true, Reason: reason}
	}
	return Verdict{Reason: reason + "; it is closed, so the call is denied"}
}
