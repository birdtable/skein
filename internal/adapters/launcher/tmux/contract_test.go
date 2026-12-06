package tmux

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// #855 (G-503): tmux runs the Launcher's contract suite, through the
// stand-in SKEIN_TMUX names: (internal/tooling/standin).
// person made by hand is the one skein did not start.
//
// What it costs when this fails: tmux closes a session that has not stood
// down, or lists a person's own session as skein's, in a way the other
// launchers do not.
func TestContract(t *testing.T) { //nolint:paralleltest // serial: each case sets SKEIN_TMUX and its fake's folder in the environment
	contract.Launcher(t, func(t *testing.T) contract.LauncherCase {
		t.Helper()
		fakeTmux(t)
		var reached atomic.Int64
		tm := &Launcher{Run: func(ctx context.Context, argv []string) ([]byte, error) {
			reached.Add(1)
			return Exec(ctx, argv)
		}}
		return contract.LauncherCase{
			Launcher: tm, Project: "acme", Agent: "builder-2", Runs: true,
			Command: cmd,
			Reached: func() int { return int(reached.Load()) },
			PlantOutside: func() spec.Handle {
				if _, err := Exec(t.Context(), []string{"tmux", "new-session", "-d", "-s", "acme_mine", "--", "sh"}); err != nil {
					t.Fatal(err)
				}
				return spec.Handle{Launcher: tm.Name(), Agent: "mine", Key: "acme_mine", Version: spec.HandleVersion}
			},
		}
	})
}
