package acceptance

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// fullAutoPruneOnTheFloor is the other half of the prune part: the last prune
// ten minutes ago, so neither prune_every nor prune_floor_every is due, and
// the disk below a floor nothing can reach. The fleet's round queues builder
// on the disk floor and prunes for that wait in the same round, deleting
// builder's scratch untouched for ten days. No person runs a command.
func fullAutoPruneOnTheFloor(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(roster, []byte(readFile(roster)+"\n[sweep]\nevery = \"10s\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	mark := time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano) + "\n"
	if err := os.WriteFile(filepath.Join(state, "pruned"), []byte(mark), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	body := readFile(mt)
	if !strings.Contains(body, enginetest.DiskOff) {
		t.Fatalf("machine.toml has no %s to raise:\n%s", enginetest.DiskOff, body)
	}
	if err := os.WriteFile(mt, []byte(strings.Replace(body, enginetest.DiskOff, `disk.available = "999T"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(state, "tidy", "agents", "builder", "scratch", "test.log")
	writeFile(t, old, strings.Repeat("x", 4096))
	at := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(old, at, at); err != nil {
		t.Fatal(err)
	}
	if r := run("plan"); !strings.Contains(r.Out(), "disk below floor") {
		t.Fatalf("plan on a disk under a floor of 999T: exit %d, want builder queued on the floor:\n%s", r.Code, r.Out())
	}
	engine := engineclient.AtSocket(state)
	if _, err := engine.Own(t.Context(), spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = engine.LetGo(t.Context(), "tidy") }()
	for end := time.Now().Add(45 * time.Second); ; {
		if _, err := os.Stat(old); os.IsNotExist(err) {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the round that queued builder on the disk floor: %s is still there 45 s on; skein prune plans:\n%s", old, run("prune").Out())
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
	// The prune marks after it deletes, so the file going is not yet the mark:
	// wait for it inside the same bound, as the file's wait did.
	for end := time.Now().Add(45 * time.Second); ; {
		after := readFile(filepath.Join(state, "pruned"))
		if after != mark {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the prune for the wait left the mark at %q\nwhat the Engine kept of its pieces (beside.json):\n%s\nwhat the Engine printed:\n%s",
				after, besideKept(env), enginetest.Output(env))
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// besideKept is every beside.json under the case's cache folder, each with
// its path: the Engine's record of when its prune began and ended, and
// whether its bound cut it, which is what a red wait on the mark needs to
// name its cause. A folder that does not read is said, never left out.
func besideKept(env map[string]string) string {
	root := env["XDG_CACHE_HOME"]
	if root == "" {
		return "(XDG_CACHE_HOME is not set)"
	}
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "beside.json" {
			return err
		}
		b.WriteString(path + ": " + readFile(path) + "\n")
		return nil
	})
	if err != nil {
		b.WriteString("(the cache folder did not read: " + err.Error() + ")")
	}
	if b.Len() == 0 {
		return "(none kept)"
	}
	return b.String()
}
