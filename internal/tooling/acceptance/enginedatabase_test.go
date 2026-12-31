package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A restart of the Engine on the same build ends the skein-database that ran
// and starts another, with the [store] values machine.toml holds by then.
//
// What it costs when this fails: a person changes [store] or finds a write
// that hangs, types the one command our notes name, and the same process goes
// on with both.
func TestARestartRunsAnotherDatabaseWithTheStoreAsItIsNow(t *testing.T) {
	t.Parallel()
	dir, env := isolate.TempDir(t), map[string]string{}
	enginetest.Start(t, dir, env)
	state := filepath.Join(env[clitest.VarState], "skein")
	was := databaseHeld(t, state)

	const set = "268435456" // 256M in bytes
	if args := databaseArgs(t, was); slices.Contains(args, set) {
		t.Fatalf("the first runs with %q before it is set", args)
	}
	machine := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	if err := os.WriteFile(machine, enginetest.Machine("[store]\nmemory = \"256M\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ends := spec.DatabaseProgram + ", process " + strconv.Itoa(was)
	r := clitest.RunIn(t, dir, env, "engine", "restart")
	if r.Code != 0 || !strings.Contains(r.Out(), ends) {
		t.Fatalf("skein engine restart: exit %d, want it to say it stops %s:\n%s", r.Code, ends, r.Out())
	}
	now := databaseHeld(t, state)
	if now == was {
		t.Fatalf("process %d still keeps the databases after the restart:\n%s", now, r.Out())
	}
	if args := databaseArgs(t, now); !slices.Contains(args, set) {
		t.Errorf("the one after the restart runs with %q, want the memory set, %s", args, set)
	}
}

// databaseHeld is the process that holds skein-database's lock in state,
// waited for: the Engine starts it as it first asks it.
func databaseHeld(t *testing.T, state string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for {
		pid, held, err := databaseclient.Held(state)
		if err != nil {
			t.Fatal(err)
		}
		if held && pid != 0 {
			return pid
		}
		select {
		case <-ctx.Done():
			t.Fatal("no skein-database holds the lock")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// databaseArgs is what the skein-database that runs as pid was started with.
func databaseArgs(t *testing.T, pid int) []string {
	t.Helper()
	all, err := proc.Args(t.Context(), spec.DatabaseProgram)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.PID == pid {
			return p.Argv
		}
	}
	t.Fatalf("no command line of process %d among %d", pid, len(all))
	return nil
}
