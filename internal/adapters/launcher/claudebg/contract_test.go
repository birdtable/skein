package claudebg

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/launchertest"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// claude --bg keeps the Launcher's contract, every row of it, through the
// stand-in SKEIN_CLAUDE names (internal/tooling/standin): the pid it names
// is the one claude's list gives, and the session a test starts through the
// stand-in alone is the one skein did not start.
//
// What it costs when this fails: skein starts, closes or lists claude's
// background sessions in a way the contract and the other launchers do
// not, or takes a person's own session for one of its agents.
func TestContract(t *testing.T) { //nolint:paralleltest // serial: each row sets SKEIN_CLAUDE and its stand-in's home in the environment
	launchertest.Run(t, func(t *testing.T) launchertest.Case {
		t.Helper()
		h := onTheFake(t)
		return launchertest.Case{
			Launcher: h.Launcher,
			Command:  builder(isolate.TempDir(t)),
			PID: func(ctx context.Context, held spec.Handle) (int, error) {
				ss, err := h.sessions(ctx)
				if err != nil {
					return 0, err
				}
				s, ok := live(ss)[held.Key]
				if !ok {
					return 0, errors.New("claude lists no process for " + held.Key)
				}
				return s.PID, nil
			},
			Runs: func(_ context.Context, held spec.Handle) (int, error) { return h.runsAs(held.Key) },
			Outside: func(ctx context.Context, name string) error {
				_, err := Exec(ctx, []string{envWord, "FAKE_CLAUDE_BG_ID=" + name, Name, "--bg", "--name=" + name})
				return err
			},
		}
	})
}
