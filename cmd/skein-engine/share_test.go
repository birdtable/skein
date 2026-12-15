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
