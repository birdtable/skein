package root

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// skein job reads its words as the agent typed them: a name, --, and the
// command, whose own flags are its, never skein's; anything else is bad
// usage. With machine.toml naming the job, the command's own exit
// status is skein's.
func TestJobReadsItsCommandAfterTheDash(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	_ = os.MkdirAll(filepath.Join(cfg, "skein"), 0o700)
	_ = os.WriteFile(filepath.Join(cfg, "skein", "machine.toml"), []byte("[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test *)\"]\n"), 0o600)
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"job", "heavy-test", "--", "sh", "-c", "exit 4", "--json"}, 4},
		{[]string{"job", "heavy-test", "sh"}, ending.Code(ending.Usage)},
		{[]string{"job", "heavy-test"}, ending.Code(ending.Usage)},
		{[]string{"job"}, 0},
	} {
		tree := newRoot("v0.1.0", "6b0dd94")
		tree.SetArgs(c.args)
		tree.SetOut(new(nopWriter))
		tree.SetErr(new(nopWriter))
		if got := exitFor(tree.Execute()); got != c.code {
			t.Errorf("%v: exit %d, want %d", c.args, got, c.code)
		}
	}
}

type nopWriter struct{}

func (*nopWriter) Write(p []byte) (int, error) { return len(p), nil }
