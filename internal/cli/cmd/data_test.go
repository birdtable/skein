package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// data says each database's size, its last measure and not the first, and
// its newest backup's age. A person's starts a stopped Engine and says so. A part that could not be read is said, with the
// rest, and fails it; no size or no backup is never 0 or left out. An
// agent's with the Engine down is unread and exits 4.
//
// What it costs when this fails: a person reads a store that does not
// answer, or was never backed up, as a sound one.
func TestDataSaysTheRecordsHealth(t *testing.T) {
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte("[backup]\nto = \"~/set\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	backups := &fakeBackups{made: []spec.DatabaseBackup{{Database: "machine"}, {Database: "fleet-acme", Path: "/b/new", Taken: now.Add(-3 * time.Hour)}}}
	sizes := []spec.DatabaseSize{
		{Database: "fleet-acme", Bytes: 5 << 20, MeasuredAt: now.Add(-time.Hour)},
		{Database: "fleet-acme", Bytes: 1 << 20, MeasuredAt: now.Add(-25 * time.Hour)},
	}
	var unread error
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return &fakeDoor{upAt: 1} })
	swap(t, &EngineBackups, func(string) spec.EngineBackups { return backups })
	swap(t, &EngineSizes, func(string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
		return func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
			if unread != nil {
				return nil, unread
			}
			return sizes, nil
		}
	})
	data := func(what string, want int, words ...string) {
		t.Helper()
		out, code := capture(t, func() int { return Data(t.Context(), d, false) })
		if code != want {
			t.Errorf("%s: exit %d, want %d:\n%s", what, code, want, out)
		}
		says(t, what, out, words...)
	}
	data("a sound store", 0, "machine  size not measured yet  no backup yet", "fleet-acme  5.0 MiB  backed up 3 hours ago", filepath.Join(root, "set"), "2 databases, 5.0 MiB")
	out, code := capture(t, func() int { return Data(t.Context(), d, true) })
	var r DataReport
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 0 || len(r.Databases) != 2 || r.Databases[0].Bytes != nil || *r.Databases[1].Bytes != 5<<20 {
		t.Errorf("--json: exit %d, %v:\n%s", code, err, out)
	}
	unread = errors.New("the disk is away")
	data("sizes unread", ending.Code(ending.Failed), "sizes unread: the disk is away", "fleet-acme  size not measured yet  backed up 3 hours ago")
	unread, backups.held = nil, errors.New("the store is broken")
	data("the store broken", ending.Code(ending.Failed), "the store is broken")

	backups.held = nil
	swap(t, &loginServiceHere, true) // the unit is the fake's, whatever system this is
	unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
	engineHere(t, &fakeDoor{}, unit)
	t.Setenv("SKEIN_AGENT", "builder-2")
	data("an agent's, the Engine down", ending.Code(ending.NotReady), pastUnread)
	if unit.starts != 0 {
		t.Errorf("an agent's data started the Engine %d times", unit.starts)
	}
	t.Setenv("SKEIN_AGENT", "")
	data("a person's, the Engine down", 0, "Engine started to read the data (", "2 databases")
	if unit.starts != 1 {
		t.Errorf("a person's data started the Engine %d times, want once", unit.starts)
	}
}
