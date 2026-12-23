package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The account guard the fleet registers is handed machine.toml's
// [accounts.scoped], the map its weigh looks a start's model up in
// (account_scoped.go). The crew is built from the parsed file, with no
// process environment set.
//
// What it costs when this fails: the guard holds no map, a model's own
// weekly window is never weighed in a live run, and a start goes ahead on an
// account whose model's week is spent.
func TestTheFleetsAccountGuardHoldsTheScopedMap(t *testing.T) {
	t.Parallel()
	m, err := rostertree.ParseMachine("machine.toml", []byte("[accounts.scoped]\nopus = \"Fable\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	f := &formation.Formation{Project: "acme", Cap: 2}
	dir := isolate.TempDir(t)
	fl := &crew{Dirs: paths.Dirs{State: dir, Data: dir}, Tree: &roster.Tree{Formation: f, Machine: &m}, Roster: f, Now: time.Now}
	g, ok := fl.guards().Get(guard.NameAccount)
	if !ok {
		t.Fatalf("no %s guard", guard.NameAccount)
	}
	a, ok := g.(*guard.Account)
	if !ok {
		t.Fatalf("the %s guard is a %T", guard.NameAccount, g)
	}
	if len(a.Scoped) != 1 || a.Scoped["opus"] != "Fable" {
		t.Errorf("the account guard's map: %v", a.Scoped)
	}
}
