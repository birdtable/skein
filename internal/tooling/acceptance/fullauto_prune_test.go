package acceptance

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// fullAutoPrune is the daily half of the prune part of the full-auto case: the Engine that owns
// a fleet deletes an agent's folder no roster names at its first round, and again one that
// appears later, due machine.toml's prune_every after the last, so the disk never fills while
// nobody runs skein prune.
func fullAutoPrune(t *testing.T) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	body := readFile(mt) + "disk.prune_every = \"2s\"\n"
	if err := os.WriteFile(mt, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := machine.ParseConfig(mt, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	every, _ := m.PruneTimes()
	agents := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents")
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
				log, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "watch.log"))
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
	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	if _, err := engine.Own(t.Context(), spec.Fleet{Name: "tidy", File: filepath.Join(dir, "skein.toml")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = engine.LetGo(t.Context(), "tidy") }()
	gone("the Engine's first prune", first, 2*time.Minute)
	later := orphan("left")
	gone("the Engine's next prune, prune_every after the first", later, every+2*time.Minute)
}
