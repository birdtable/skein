//go:build cgo

package store

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The machine's registry of projects is the machine database's projects
// rows: each by its name with its roster's full path, written over by the
// same name, dropped by forgetting, and kept when the database is opened
// again.
//
// What it costs when this fails: a project a person registered is not
// found by its name, or one forgotten still is.
func TestTheMachinesProjectsAreRows(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	d := paths.Dirs{State: isolate.TempDir(t)}
	w, err := OpenMachineWriter(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := w.Projects(ctx); err != nil || len(got) != 0 {
		t.Fatalf("a new database's projects: %v, %v", got, err)
	}
	if err := w.PutProject(ctx, spec.ProjectEntry{Name: "acme", File: "skein.toml"}); err == nil {
		t.Error("a roster by a relative path was kept")
	}
	at := time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)
	acme, tidy := spec.ProjectEntry{Name: "acme", File: "/srv/acme/skein.toml", Registered: at}, spec.ProjectEntry{Name: "tidy", File: "/srv/tidy/skein.toml", Registered: at}
	for _, e := range []spec.ProjectEntry{tidy, acme} {
		if err := w.PutProject(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	moved := spec.ProjectEntry{Name: "tidy", File: "/srv/tidy2/skein.toml", Registered: at}
	if err := w.PutProject(ctx, moved); err != nil {
		t.Fatal(err)
	}
	if gone, err := w.ForgetProject(ctx, "nobody"); err != nil || gone {
		t.Errorf("forgetting what was not there: %v, %v", gone, err)
	}
	if gone, err := w.ForgetProject(ctx, "acme"); err != nil || !gone {
		t.Errorf("forgetting acme: %v, %v", gone, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w, err = OpenMachineWriter(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	got, err := w.Projects(ctx)
	if err != nil || len(got) != 1 || got[0] != moved {
		t.Errorf("after reopening: %v, %v, want %v", got, err, moved)
	}
}
