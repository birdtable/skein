//go:build windows

package proc

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// On Windows go-proc's table holds this process, under its parent,
// with a start When reads, a working set and its name; Start names the same
// start, a pid no process has is ErrGone, and its footprint, gopsutil's, is
// read.
//
// What it costs when this fails: status and the view read no agent's tree on
// Windows, or take a live session for a dead one.
func TestTheWindowsTableHoldsThisProcess(t *testing.T) {
	tab, err := ReadTable()
	if err != nil {
		t.Fatal(err)
	}
	me, ok := tab[os.Getpid()]
	if !ok || me.PPID != os.Getppid() || me.RSS <= 0 || me.Name == "" {
		t.Fatalf("this process in the table: %+v (found %v)", me, ok)
	}
	at, ok := When(me.Start)
	if !ok || at.After(time.Now()) || at.Before(time.Now().Add(-24*time.Hour)) {
		t.Errorf("its start %q reads as %v (%v)", me.Start, at, ok)
	}
	if got, err := Start(os.Getpid()); err != nil || got != me.Start {
		t.Errorf("Start: %q %v, want %q", got, err, me.Start)
	}
	if Alive(os.Getpid(), me.Start) != spec.Yes {
		t.Error("this process, by its own start, is not alive")
	}
	if _, err := Start(1 << 30); !errors.Is(err, ErrGone) {
		t.Errorf("a pid no process has: %v, want ErrGone", err)
	}
	if n, err := Footprint(os.Getpid()); err != nil || n <= 0 {
		t.Errorf("footprint: %d %v", n, err)
	}
}
