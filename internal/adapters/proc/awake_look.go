package proc

import (
	"context"
	"fmt"
	"strings"
	"time"

	gp "github.com/birdtable/go-proc/proc"
)

// holdLook is whether pgrep sees a hold running with args. Only its exit 1
// says there is none: any other failure (exit 3, a host whose process list
// cannot be read, or no answer in its second) is an error, so a caller
// never reads it as none and starts a second hold (#3582).
func holdLook(run func(context.Context, gp.Cmd) (gp.Result, error), args []string) (bool, error) {
	r, err := run(context.Background(), gp.Cmd{ //nolint:forbidigo // go.concurrency.1: a hook's one-second look, with no caller's context to take
		Path: pgrepPath, Args: []string{"-x", "-f", strings.Join(args, " ")},
		Timeout: time.Second, MaxOutput: 64 << 10,
	})
	switch {
	case err == nil && r.Code == 0:
		return true, nil
	case r.Code == 1:
		return false, nil
	case err != nil:
		return false, fmt.Errorf("pgrep: %w", err)
	}
	return false, fmt.Errorf("pgrep exited %d", r.Code)
}

// unlooked is what a hold says when the look failed (R9: the start goes on,
// and its event records why).
func unlooked(err error) string {
	return "unheld: could not look for a hold already there, so none was started and the machine may sleep unless one was: " + err.Error()
}
