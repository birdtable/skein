package jobs

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A build that wired no machine is told so by every read of the slots and
// every wait for one, and the disk floor says it was not read.
//
// What it costs when this fails: a program that forgot the wiring reads every
// slot as free, and heavy runs start side by side.
func TestSlotsWithNoMachineWiredAreUnreadNeverFree(t *testing.T) { //nolint:paralleltest // serial: it takes the wired machine away
	t.Cleanup(kspec.RegisterJobMachine(nil))
	dir := isolate.TempDir(t)
	if st, err := Read(dir, 2); !errors.Is(err, kspec.ErrNotRegistered) || st.Free != 0 {
		t.Errorf("read %+v, %v; want no free slot and ErrNotRegistered", st, err)
	}
	if h, err := Acquire(t.Context(), Spec{Dir: dir, Slots: 1}); !errors.Is(err, kspec.ErrNotRegistered) || h != nil {
		t.Errorf("a wait gave %+v, %v; want no slot and ErrNotRegistered", h, err)
	}
	d := paths.Dirs{State: dir, Config: isolate.TempDir(t)}
	if why, err := BelowFloor(d); !errors.Is(err, kspec.ErrNotRegistered) || why != "" {
		t.Errorf("the disk floor said %q, %v; want ErrNotRegistered", why, err)
	}
}
