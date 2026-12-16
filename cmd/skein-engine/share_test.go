//go:build cgo

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The Engine opens each fleet's database and the machine's on the share
// the machine file's [store] says as it opens them: its memory and
// machine_memory, and the defaults without a file or with one check
// refuses.
//
// What it costs when this fails: a person who bounds the Engine's
// databases in machine.toml sees no change, and the Engine holds a bound a
// database it opens, whatever the machine has.
func TestTheEngineOpensItsDatabasesOnTheMachineFilesShare(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	type memory interface {
		Memory(ctx context.Context) (string, int64, error)
	}
	type closer interface{ Close() error }
	for _, c := range []struct {
		file        string
		fleet, mach int64
	}{
		{file: "", fleet: spec.DefaultFleetDatabaseMemory, mach: spec.DefaultMachineDatabaseMemory},
		{file: "[store]\nmemory = \"72M\"\nmachine_memory = \"64M\"\nthreads = 2\n", fleet: 72 << 20, mach: 64 << 20},
		{file: "[store]\nmemory = \"32M\"\n", fleet: spec.DefaultFleetDatabaseMemory, mach: spec.DefaultMachineDatabaseMemory},
	} {
		root := isolate.TempDir(t)
		if c.file != "" {
			if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		b := databases{dirs: paths.Dirs{Home: root, Config: root, State: filepath.Join(root, "state")}}
		fleet, err := b.Fleet(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		mach, err := b.Machine(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for name, o := range map[string]struct {
			db   any
			want int64
		}{"acme's": {fleet, c.fleet}, "the machine's": {mach, c.mach}} {
			m, ok := o.db.(memory)
			if !ok {
				t.Fatalf("%s database says nothing of its memory", name)
			}
			limit, _, err := m.Memory(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := mebibytes(t, limit); got != o.want {
				t.Errorf("%q: %s database's memory_limit is %s, want %d MiB", c.file, name, limit, o.want>>20)
			}
			if err := o.db.(closer).Close(); err != nil {
				t.Error(err)
			}
		}
	}
}

// With no bound in the machine file, a database opens on a share that fits
// its file as it is: twice its size over the default, read from the file at
// the database's own path, and the default for a database not made yet. A
// bound the file sets is the bound, whatever the size.
//
// What it costs when this fails: a fleet whose history passed the default
// fills its bound, and a send can't wake its agent until a person sets
// [store] memory by hand.
func TestAnUnsetShareFitsTheDatabasesFile(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, Config: root, State: filepath.Join(root, "state")}
	sparse := func(path string, size int64) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
	}
	if fleet, mach := shares(d, "acme"); fleet != spec.FleetShare() || mach != spec.MachineShare() {
		t.Errorf("no database made: %+v, %+v, want the defaults", fleet, mach)
	}
	fp, err := d.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	mp, err := d.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	sparse(fp, 267<<20)
	sparse(mp, 465<<20)
	if fleet, mach := shares(d, "acme"); fleet.Memory != 534<<20 || mach.Memory != 930<<20 {
		t.Errorf("a fleet's 267 MiB file and the machine's 465: %d and %d MiB, want 534 and 930", fleet.Memory>>20, mach.Memory>>20)
	}
	if fleet, _ := shares(d, "other"); fleet != spec.FleetShare() {
		t.Errorf("another fleet, no file: %+v, want the default", fleet)
	}
	if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte("[store]\nmemory = \"72M\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fleet, mach := shares(d, "acme"); fleet.Memory != 72<<20 || mach.Memory != 930<<20 {
		t.Errorf("memory set: %d and %d MiB, want 72 as set and 930 fitted", fleet.Memory>>20, mach.Memory>>20)
	}
}
