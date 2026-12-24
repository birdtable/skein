package cmd

// skein ci wait: how CI runs ended, for an agent that would otherwise poll
// the forge, whose hourly quota every fleet shares.

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/birdtable/skein/internal/app/ciwait"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// CIWaitOptions are ci wait's arguments: a repo, its runs' ids, and how long
// to wait at most.
type CIWaitOptions struct {
	Repo    string
	IDs     []string
	Timeout time.Duration
}

// CIWait waits for o's runs and exits by how they ended (ciwait.Wait).
func CIWait(ctx context.Context, o CIWaitOptions) int {
	ask := ciwait.Ask{Repo: o.Repo, IDs: o.IDs, Timeout: o.Timeout}
	if wrong := ask.Wrong(); wrong != "" {
		return ending.As(ending.Usage, ui.Die("%s", wrong))
	}
	forge, ok := watch.WiredForge().(ciwait.Forge)
	if !ok {
		return ending.As(ending.NotReady, ui.Die("this skein reads no forge's CI runs"))
	}
	out, errOut := Console().Passthrough()
	to := func(w io.Writer, before string) func(string) {
		return func(s string) { _, _ = fmt.Fprintln(w, before+s) } //nolint:errcheck // a stream that fails has no one to tell
	}
	sleep := func(ctx context.Context, d time.Duration) error {
		pause(ctx, d)
		return ctx.Err()
	}
	return ciwait.Wait(ctx, ciwait.Deps{Forge: forge, Now: time.Now, Sleep: sleep, Say: to(out, ""), Note: to(errOut, "skein: ")}, ask)
}
