package engineclient

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The Engine is asked only on a machine that has its database: with none it
// never held a call here, and the read answers none without dialling.
//
// What it costs when this fails: doctor --edges says skein-engine unread
// and exits failed on every machine that never ran it.
func TestTheEngineIsAskedOnlyWhereItsDatabaseIs(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	sums, err := MachineSumsAt(state).MachineEventSums(t.Context(), "skein.edge.", time.Time{}, time.Now())
	if err != nil || len(sums) != 0 {
		t.Errorf("no machine database: sums %v, err %v; want none, and no dial", sums, err)
	}
	p, err := paths.Dirs{State: state}.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := MachineSumsAt(state).(Client); !ok {
		t.Errorf("a machine database at %s: the Engine would not be asked", p)
	}
}
