package root

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// skein job reads its words as the agent typed them: a name, --, and the
// command, whose own flags are its, never skein's; anything else is bad
// usage. With machine.toml naming the job, the command's own exit
// status is skein's.
func TestJobReadsItsCommandAfterTheDash(t *testing.T) {
	ownRun(t)
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "LOCALAPPDATA"} { // the last is where Windows keeps skein's folders
		t.Setenv(k, t.TempDir())
	}
	d, err := dirs.ReadHere(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(d.Config, 0o700)
	_ = os.WriteFile(filepath.Join(d.Config, "machine.toml"), []byte("[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test *)\"]\n"), 0o600)
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"job", "heavy-test", "--", "sh", "-c", "exit 4", "--json"}, 4},
		{[]string{"job", "heavy-test", "sh"}, ending.Code(ending.Usage)},
		{[]string{"job", "heavy-test"}, ending.Code(ending.Usage)},
		{[]string{"job"}, 0},
		{[]string{"job", "--detach"}, ending.Code(ending.Usage)},
		{[]string{"job", "wait"}, ending.Code(ending.Usage)},
		{[]string{"job", "heavy-test", "--detach", "sh"}, ending.Code(ending.Usage)},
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
