package superset

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// #856 (G-503): Superset runs the Launcher's contract suite, through the
// stand-in SKEIN_SUPERSET names. Every call that reaches superset is
// counted, and a workspace a person made by hand in acme's Superset
// project is the one skein did not start.
//
// What it costs when this fails: Superset closes a workspace that has not
// stood down, or lists skein's own workspaces as a person's, so a stop
// leaves them and nothing closes them (R2).
func TestContract(t *testing.T) { //nolint:paralleltest // serial: each case sets SKEIN_SUPERSET and its fake's folder in the environment
	contract.Launcher(t, func(t *testing.T) contract.LauncherCase {
		t.Helper()
		dir := fakeSuperset(t)
		var reached atomic.Int64
		s := &Launcher{Records: t.TempDir(), Run: func(ctx context.Context, argv []string) ([]byte, error) {
			reached.Add(1)
			return Exec(ctx, argv)
		}}
		return contract.LauncherCase{
			Launcher: s, Project: "acme", Agent: "builder-2", Runs: true,
			Command: spec.Command{Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--", "Pick up your next ticket."}},
			Reached: func() int { return int(reached.Load()) },
			PlantOutside: func() spec.Handle {
				c := exec.Command(os.Getenv("SKEIN_SUPERSET"), "workspaces", "create", "--local", "--project", acmeProject, "--name", "notes", "--checkout", "local", "--json") //nolint:gosec,noctx // the test's own fake
				c.Env = append(testkit.Clean(os.Environ()), "SKEIN_FAKE_SUPERSET_DIR="+dir)
				out, err := c.Output()
				if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
					t.Fatalf("%v %s", err, ee.Stderr)
				}
				if err != nil {
					t.Fatal(err)
				}
				var made struct {
					Workspace struct{ ID string } `json:"workspace"`
				}
				if err := json.Unmarshal(out, &made); err != nil {
					t.Fatal(err)
				}
				return spec.Handle{Launcher: s.Name(), Agent: "notes", Key: made.Workspace.ID, Version: spec.HandleVersion}
			},
			Skip: map[string]string{"List": "Superset's stop closes the terminal and keeps the workspace, which List still holds (#856)"},
		}
	})
}
