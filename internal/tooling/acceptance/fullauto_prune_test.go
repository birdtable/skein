package acceptance

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// fullAutoPrune is the daily half of the prune part of the full-auto case: the Engine that owns
// a fleet deletes an agent's folder no roster names at its first round, and again one that
// appears later, due machine.toml's prune_every after the last, so the disk never fills while
// nobody runs skein prune.
func fullAutoPrune(t *testing.T) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	mt := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	body := readFile(mt) + "disk.prune_every = \"2s\"\n"
	if err := os.WriteFile(mt, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := rostertree.ParseMachine(mt, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	every, _ := m.PruneTimes()
	agents := filepath.Join(env[clitest.VarState], "skein", "tidy", "agents")
	orphan := func(name string) string {
		t.Helper()
		writeFile(t, filepath.Join(agents, name, "scratch", "notes.md"), "x")
		return filepath.Join(agents, name)
	}
	gone := func(what, folder string, within time.Duration) {
		t.Helper()
		for end := time.Now().Add(within); ; {
			if _, err := os.Stat(folder); os.IsNotExist(err) {
				return
			}
			if time.Now().After(end) {
				log, _ := os.ReadFile(filepath.Join(env[clitest.VarState], "skein", "tidy", "watch.log"))
				t.Fatalf("%s: %s is still there after %s; the worker's log:\n%s", what, folder, within, log)
			}
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	first := orphan("gone")
	keptByTheEngine(t, dir, env, run)
	gone("the Engine's first prune", first, 2*time.Minute)
	later := orphan("left")
	gone("the Engine's next prune, prune_every after the first", later, every+2*time.Minute)
}
