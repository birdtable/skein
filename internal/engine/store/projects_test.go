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

// The writer reads the registry from the database once and answers from
// memory until one of its own writes moves it: a row the database gained
// past the writer is not read, and a put or a forget is read at once. The
// writer is the registry's one writer, so in the Engine nothing else
// moves it.
//
// What it costs when this fails: every hook call the Engine answers runs a
// statement for the registry, which no write has moved, on the hook's own
// path, against a p99 of 20 ms.
func TestTheRegistryIsReadOnceUntilAWriteMovesIt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)
	acme := spec.ProjectEntry{Name: "acme", File: "/srv/acme/skein.toml", Registered: at}
	if err := w.PutProject(ctx, acme); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Projects(ctx); err != nil || len(got) != 1 {
		t.Fatalf("the first read: %v, %v", got, err)
	}
	if _, err := w.s.db.ExecContext(ctx, `INSERT INTO projects (name, roster, registered_at) VALUES ('past', '/srv/past/skein.toml', ?)`, at); err != nil {
		t.Fatal(err)
	}
	got, err := w.Projects(ctx)
	if err != nil || len(got) != 1 || got[0] != acme {
		t.Errorf("a second read with no write between read the database again: %v, %v", got, err)
	}
	got[0].Name = "changed" // a caller's copy is its own
	tidy := spec.ProjectEntry{Name: "tidy", File: "/srv/tidy/skein.toml", Registered: at}
	if err := w.PutProject(ctx, tidy); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Projects(ctx); err != nil || len(got) != 3 || got[0] != acme || got[2] != tidy {
		t.Errorf("after a put: %v, %v, want acme, past and tidy", got, err)
	}
	if _, err := w.ForgetProject(ctx, "past"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Projects(ctx); err != nil || len(got) != 2 || got[0] != acme || got[1] != tidy {
		t.Errorf("after a forget: %v, %v, want acme and tidy", got, err)
	}
}

// A read that began before a write keeps nothing: what it read may be from
// before the write, and the next read reads the database again.
//
// What it costs when this fails: a project registered while a hook's
// lookup was reading stays unknown to every hook until the next write.
func TestARegistryReadThatAWriteOvertookIsNotKept(t *testing.T) {
	t.Parallel()
	var k keptProjects
	_, held, moved := k.get()
	if held {
		t.Fatal("a new writer holds a registry")
	}
	k.drop() // a write commits while the read runs
	k.keep([]spec.ProjectEntry{{Name: "acme"}}, moved)
	if _, held, _ := k.get(); held {
		t.Error("a read a write overtook was kept")
	}
	_, _, moved = k.get()
	k.keep([]spec.ProjectEntry{{Name: "acme"}, {Name: "tidy"}}, moved)
	if got, held, _ := k.get(); !held || len(got) != 2 {
		t.Errorf("a read no write overtook: %v, held %v", got, held)
	}
}
