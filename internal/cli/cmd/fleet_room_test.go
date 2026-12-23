package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// nowhereLocker is a lock this test never takes.
type nowhereLocker struct{}

func (nowhereLocker) Lock(string, time.Duration) (spec.Held, error) { return nil, spec.ErrBusy }

// A command's crew, which no worker round gave a row sender, builds its
// machine's turn with the binary's lock wired: a start, up or release the
// Engine's worker serves runs on such a crew.
//
// What it costs when this fails: every start the worker serves ends its
// worker before it says it is done, and nothing starts (drain 106a).
func TestACommandsCrewBuildsTheMachinesTurn(t *testing.T) { //nolint:paralleltest // serial: it sets the binary's lock
	was := RoomLocker
	t.Cleanup(func() { RoomLocker = was })
	RoomLocker = nowhereLocker{}
	m, err := rostertree.ParseMachine("machine.toml", nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &formation.Formation{Project: "acme", Cap: 2}
	dir := isolate.TempDir(t)
	fl := &crew{Dirs: paths.Dirs{State: dir, Data: dir}, Tree: &roster.Tree{Formation: f, Machine: &m}, Roster: f, Now: time.Now}
	if fl.Rows != nil {
		t.Fatal("the crew has a row sender: it is not a command's")
	}
	if fl.roomTurn() == nil {
		t.Error("no machine's turn was built with the lock wired")
	}
}
