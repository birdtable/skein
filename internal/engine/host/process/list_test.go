package process

import (
	"io"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// listingMachine is a machine's database that keeps the list of fleets.
type listingMachine struct {
	io.Closer
	list *heldList
}

func (m listingMachine) FleetList() spec.FleetList { return m.list }

// The engine keeps its fleets where its Config says, and with none said in
// the machine's database it has open, read at each call, so a restore's
// new database is the one written; a machine's database that keeps no list
// is no list at all.
//
// What it costs when this fails: a restarted Engine owns none of the
// fleets handed to the one before, or a restore's database is shadowed by
// the one it replaced.
func TestTheEnginesListIsTheMachinesDatabaseUnlessItsConfigNamesOne(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	acme := spec.Fleet{Name: "acme", File: "/acme/skein.toml"}

	first := &heldList{}
	fl := &Fleets{machine: listingMachine{list: first}}
	list := listOf(Config{}, fl)
	if list == nil {
		t.Fatal("the machine's database keeps the list, and listOf names none")
	}
	if _, err := list.Hand(ctx, acme); err != nil {
		t.Fatal(err)
	}
	if have, _ := first.Read(ctx); len(have) != 1 || have[0].Name != "acme" {
		t.Errorf("handed acme, the machine's database holds %+v", have)
	}
	restored := &heldList{}
	fl.machine = listingMachine{list: restored}
	if have, err := list.Read(ctx); err != nil || len(have) != 0 {
		t.Errorf("after a restore the list read %+v (%v), want the restored database's, empty", have, err)
	}

	named := &heldList{}
	if got := listOf(Config{List: named}, fl); got != spec.FleetList(named) {
		t.Errorf("the Config's list is %T, listOf gave %T", named, got)
	}
	if got := listOf(Config{}, &Fleets{machine: io.NopCloser(nil)}); got != nil {
		t.Errorf("a machine's database with no list gave %T, want none", got)
	}
}
