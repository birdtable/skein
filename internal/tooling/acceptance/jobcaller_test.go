package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Through the binary: a run ends once the shell that started it is gone, with
// every program of it, and its slot is free.
//
// What it costs when this fails: a test run whose caller was stopped goes on
// for minutes, with its memory and its slot, for nobody.
func TestAJobRunEndsWithTheShellThatStartedIt(t *testing.T) {
	t.Parallel()
	env := heavyTestMachine(t)
	dir := isolate.TempDir(t)
	beats := func() int64 {
		i, err := os.Stat(filepath.Join(dir, "beat"))
		if err != nil {
			return 0
		}
		return i.Size()
	}
	said, err := os.Create(filepath.Join(dir, "said"))
	if err != nil {
		t.Fatal(err)
	}
	defer said.Close()
	// The caller starts the run, waits until its command beats, and ends. A
	// command skein fails to end stops once the test's folder is gone.
	const script = `"$0" job heavy-test -- sh -c 'while echo up >> beat; do sleep 0.1; done' &
i=0
while [ ! -f beat ] && [ $i -lt 600 ]; do sleep 0.1; i=$((i+1)); done`
	caller := exec.CommandContext(t.Context(), "sh", "-c", script, clitest.Binary(t)) //nolint:gosec // the test's own line
	caller.Dir, caller.Stdout, caller.Stderr = dir, said, said
	caller.Env = testkit.Clean(os.Environ())
	for k, v := range asCaller(env, "builder-2") {
		caller.Env = append(caller.Env, k+"="+v)
	}
	if err := caller.Run(); err != nil {
		t.Fatalf("the caller: %v", err)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(time.Minute); !ok(); time.Sleep(50 * time.Millisecond) { //nolint:forbidigo // sleep-polls: a real child run, which signals nothing
			if time.Now().After(end) {
				out, _ := os.ReadFile(said.Name())
				t.Fatalf("after a minute: %s\n%s", what, out)
			}
		}
	}
	until("the run's command did not start", func() bool { return beats() > 0 })
	until("the command still runs, its caller gone", func() bool {
		was := beats()
		time.Sleep(2 * time.Second) //nolint:forbidigo // sleep-polls: a command that ended beats no more
		return beats() == was
	})
	until("the slot is still held", func() bool {
		r := clitest.RunIn(t, dir, asCaller(env, ""), "job")
		return strings.Contains(r.Stdout, "1 of 1 slots free")
	})
}
