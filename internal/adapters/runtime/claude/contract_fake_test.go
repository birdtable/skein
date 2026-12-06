package claude

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// Claude keeps the Runtime port over its own runner, Exec, with the fake
// claude SKEIN_CLAUDE names in the machine's place: a claude that answers,
// and one whose --version holds no version, which Detect must call an
// error. It never runs the machine's claude, and the fake starts nothing.
//
// What it costs when this fails: the port holds over a runner the test
// wrote and breaks over the one skein runs, so a claude that says no
// version reads as one with an empty version.
func TestContractOnTheFakeClaude(t *testing.T) {
	fake := standin.Place(t, t.TempDir(), "claude")
	t.Setenv("SKEIN_CLAUDE", fake)
	for name, says := range map[string]string{"a claude that answers": "", "a claude that says no version": "unknown"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("FAKE_CLAUDE_VERSION", says)
			contract.Runtime(t, func(t *testing.T) contract.RuntimeCase {
				home := t.TempDir()
				records := filepath.Join(home, "sessions")
				if err := os.MkdirAll(records, 0o700); err != nil {
					t.Fatal(err)
				}
				for file, body := range map[string]string{"7.json": `{"pid":7,"cwd":"/x","status":"idle"}`, "8.json": `{"pid":`} {
					if err := os.WriteFile(filepath.Join(records, file), []byte(body), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				var ran []string
				c := &Claude{Homes: []Home{{Label: "default", Dir: home, Default: true}}, Run: func(ctx context.Context, call Call) ([]byte, error) {
					ran = append(ran, call.String())
					return Exec(ctx, call)
				}}
				return contract.RuntimeCase{Runtime: c, Ran: func() []string { return ran }, Session: spec.SessionRef{Runtime: "claude", ID: sid}}
			})
		})
	}
}
