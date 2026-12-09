package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// fullAutoPrune: the Engine prunes the agents' folders on its own. The
// fleet's first round, with nothing pruned yet, deletes on-demand builder's
// scratch untouched for ten days; then, with the last prune ten minutes ago
// and the disk below a floor nothing can reach, builder made auto again is
// queued on the disk floor by the fleet's round, which prunes for it, though
// prune_floor_every's hour has not passed. No person runs a command.
func fullAutoPrune(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	// builder on demand, so the fleet's rounds never start it and its folder is not a live agent's
	roster := filepath.Join(dir, "skein.toml")
	body := readFile(roster)
	if !strings.Contains(body, `{ kind = "builder"`) {
		t.Fatalf("init's roster names no builder:\n%s", body)
	}
	body = strings.Replace(body, `{ kind = "builder"`, `{ kind = "builder", start = "on-demand"`, 1) + "\n[sweep]\nevery = \"10s\"\n"
	if err := os.WriteFile(roster, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	scratch := filepath.Join(state, "tidy", "agents", "builder", "scratch")
	old := func(name string) string {
		t.Helper()
		p := filepath.Join(scratch, name)
		if err := os.MkdirAll(scratch, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Repeat("x", 4096)), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-10 * 24 * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	gone := func(p, why string) {
		t.Helper()
		for end := time.Now().Add(45 * time.Second); time.Now().Before(end); {
			if _, err := os.Stat(p); os.IsNotExist(err) {
				return
			}
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(200 * time.Millisecond):
			}
		}
		t.Fatalf("%s: %s is still there 45 s on; skein prune plans:\n%s", why, p, run("prune").Out())
	}

	// the daily prune: nothing pruned yet, so the fleet's first round prunes
	first := old("build.log")
	if _, err := engineclient.AtSocket(state).Own(t.Context(), "tidy", roster); err != nil {
		t.Fatal(err)
	}
	gone(first, "the first round, with nothing pruned yet")
	if _, err := os.Stat(filepath.Join(state, "pruned")); err != nil {
		t.Fatalf("the prune left no mark of when it ran: %v", err)
	}

	// a start on the disk floor: the last prune ten minutes ago, so only its wait makes one due
	mark := time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano) + "\n"
	if err := os.WriteFile(filepath.Join(state, "pruned"), []byte(mark), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	body = readFile(mt)
	if !strings.Contains(body, enginetest.DiskOff) {
		t.Fatalf("machine.toml has no %s to raise:\n%s", enginetest.DiskOff, body)
	}
	if err := os.WriteFile(mt, []byte(strings.Replace(body, enginetest.DiskOff, `disk.available = "999T"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	second := old("test.log")
	// builder back to auto, so the fleet's next round starts it and queues it on the floor
	if err := os.WriteFile(roster, []byte(strings.Replace(readFile(roster), `, start = "on-demand"`, "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("plan"); !strings.Contains(r.Out(), "disk below floor") {
		t.Fatalf("plan on a disk under a floor of 999T: exit %d, want builder queued on the floor:\n%s", r.Code, r.Out())
	}
	gone(second, "the round that queued builder on the disk floor")
	if after := readFile(filepath.Join(state, "pruned")); after == mark {
		t.Errorf("the prune for the wait left the mark at %q", after)
	}
}
