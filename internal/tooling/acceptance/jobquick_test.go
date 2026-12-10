package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Through the binary: with the tests job's one slot held, a go test of a few
// packages starts at once and says it took no slot, and a go test of the whole
// tree still queues behind the holder, naming its place.
//
// What it costs when this fails: a one-second test waits minutes behind a
// heavy run, or a whole-tree run rides past the queue and loads the machine.
func TestAQuickTestRunTakesNoSlot(t *testing.T) {
	t.Parallel()
	_, env, _ := grown(t)
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, enginetest.Machine("[jobs.tests]\nslots = 1\nquick_packages = 3\ncommands = [\"Bash(*go test *)\"]\n"), 0o600)
	// a go that only says it ran, so no toolchain is needed
	bin := isolate.TempDir(t)
	fake := filepath.Join(bin, "go")
	isolate.WriteProgram(t, fake, []byte("#!/bin/sh\necho \"fake go $*\"\n"), 0o700)
	ready := filepath.Join(isolate.TempDir(t), "ready")
	holder := clitest.Start(t, isolate.TempDir(t), asCaller(env, "builder-2"), "job", "tests", "--", "sh", "-c", "echo up > "+ready+"; exec sleep 60")
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) && !fileHas(ready) {
		time.Sleep(20 * time.Millisecond) //nolint:forbidigo // sleep-polls: a real child run, which signals nothing
	}
	if !fileHas(ready) {
		t.Fatalf("the holder did not start:\n%s", holder.Out())
	}
	quick := clitest.RunIn(t, isolate.TempDir(t), asCaller(env, "builder-3"), "job", "tests", "--", fake, "test", "./internal/jobs", "./internal/machine")
	if quick.Code != 0 || !strings.Contains(quick.Stdout, "fake go test ./internal/jobs ./internal/machine") || !strings.Contains(quick.Stderr, "no slot") {
		t.Errorf("a quick run beside a held slot: exit %d\nstdout:\n%s\nstderr:\n%s", quick.Code, quick.Stdout, quick.Stderr)
	}
	whole := clitest.Start(t, isolate.TempDir(t), asCaller(env, "builder-4"), "job", "tests", "--", fake, "test", "./...")
	time.Sleep(time.Second) //nolint:forbidigo // gives a run that must still be waiting time to show it started
	if out := whole.Out(); strings.Contains(out, "fake go test") || !strings.Contains(out, "builder-2") {
		t.Errorf("a whole-tree run beside a held slot should queue behind builder-2:\n%s", out)
	}
}
