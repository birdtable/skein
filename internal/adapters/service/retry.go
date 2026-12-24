package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	gp "github.com/birdtable/go-proc/service"
)

// bootstrapBackoff is the wait before each new try of a bootstrap launchd
// refused as busy: the label it replaces takes a few seconds to go away.
var bootstrapBackoff = []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} //nolint:gochecknoglobals // a table, never changed

// busyExits are the codes launchctl bootstrap gives while the label it
// replaces is still going away: 5, Input/output error, and 37, operation
// already in progress. The same call a moment later takes.
var busyExits = []int{5, 37} //nolint:gochecknoglobals // a table, never changed

// pause waits d, or until ctx ends.
func (h Host) pause(ctx context.Context, d time.Duration) error {
	if h.Pause != nil {
		return h.Pause(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// runner is h.Run, except that a launchctl bootstrap that exits busy is run
// again after each wait of bootstrapBackoff, and one still busy after the
// last has what launchd holds under label appended to what it printed, so
// the error that follows says it.
func (h Host) runner(label string) gp.Runner {
	return func(ctx context.Context, argv []string) ([]byte, int, error) {
		out, code, err := h.Run(ctx, argv)
		if len(argv) < 3 || argv[0] != gp.ManagerLaunchd.Tool() || argv[1] != "bootstrap" {
			return out, code, err
		}
		for _, wait := range bootstrapBackoff {
			if err != nil || !slices.Contains(busyExits, code) {
				return out, code, err
			}
			if err = h.pause(ctx, wait); err != nil {
				return out, code, err
			}
			out, code, err = h.Run(ctx, argv)
		}
		if err == nil && slices.Contains(busyExits, code) {
			out = append(out, []byte("\n"+h.held(ctx, argv[2], label))...)
		}
		return out, code, err
	}
}

// held says in a line what launchd holds under label in session after a
// bootstrap that never took.
func (h Host) held(ctx context.Context, session, label string) string {
	_, code, err := h.Run(ctx, []string{gp.ManagerLaunchd.Tool(), "print", session + "/" + label})
	switch {
	case err != nil:
		return fmt.Sprintf("what launchd holds under %s could not be read: %v", label, err)
	case code == 0:
		return fmt.Sprintf("%s still holds %s: the old one has not gone, so nothing new was loaded; run skein engine start once it has", gp.ManagerLaunchd, label)
	case code == 113:
		return fmt.Sprintf("%s holds no %s: nothing runs it; run skein engine start", gp.ManagerLaunchd, label)
	}
	return fmt.Sprintf("what launchd holds under %s could not be read: launchctl print exited %d", label, code)
}
