package paths

import (
	"errors"
	"path/filepath"
	"testing"
)

// A name from the environment cannot reach outside the state folder, and
// the folders are where D2 and D19 put them.
//
// What it costs when this fails: a binding written over another project's,
// or anywhere a crafted SKEIN_AGENT points.
func TestABindingPathTakesOnlyRosterNames(t *testing.T) {
	t.Parallel()
	d := Dirs{Home: "/home/someone", State: "/home/someone/.local/state/skein"}
	for _, c := range [][2]string{{"acme", "../hub"}, {"../acme", "hub"}, {"acme", ""}, {"Acme", "hub"}, {"acme", "hub/x"}} {
		if _, err := d.Agent(c[0], c[1]); err == nil {
			t.Errorf("%q %q was given a path", c[0], c[1])
		}
		if _, err := d.Scratch(c[0], c[1]); err == nil {
			t.Errorf("%q %q was given a scratch folder", c[0], c[1])
		}
	}
	if p, err := d.Agent("acme", "hub"); err != nil || p != filepath.FromSlash(d.State+"/acme/agents/hub") {
		t.Errorf("%s %v", p, err)
	}
	if p, err := d.Scratch("acme", "hub"); err != nil || p != filepath.FromSlash("/home/someone/.local/state/skein/acme/agents/hub/scratch") {
		t.Errorf("%s %v", p, err)
	}
	// A state folder that was not read names no path, not one under
	// the working folder
	if p, err := (Dirs{}).Agent("acme", "hub"); !errors.Is(err, ErrNoState) {
		t.Errorf("no state folder gave %q, %v", p, err)
	}
}

// Each fleet's database sits in its own folder beside its ledger, and the
// machine's in the machine's folder, which no project can be named.
//
// What it costs when this fails: two fleets write one database, or a
// crafted name puts a fleet's database outside the state folder.
func TestEachFleetHasItsOwnDatabaseAndTheMachineOne(t *testing.T) {
	t.Parallel()
	d := Dirs{Home: "/h", State: "/s"}
	for fleet, want := range map[string]string{
		"acme": "/s/acme/fleet.duckdb",
		"tidy": "/s/tidy/fleet.duckdb",
	} {
		if p, err := d.FleetDatabase(fleet); err != nil || p != filepath.FromSlash(want) {
			t.Errorf("FleetDatabase(%q) = %q, %v; want %q", fleet, p, err, want)
		}
	}
	if p, err := d.MachineDatabase(); err != nil || p != filepath.FromSlash("/s/_machine/machine.duckdb") {
		t.Errorf("MachineDatabase() = %q, %v", p, err)
	}
	for _, bad := range []string{"", "../acme", "Acme", "_machine", "acme/x"} {
		if p, err := d.FleetDatabase(bad); err == nil {
			t.Errorf("FleetDatabase(%q) gave %q", bad, p)
		}
	}
	if _, err := (Dirs{}).FleetDatabase("acme"); !errors.Is(err, ErrNoState) {
		t.Errorf("no state folder gave a fleet database: %v", err)
	}
	if _, err := (Dirs{}).MachineDatabase(); !errors.Is(err, ErrNoState) {
		t.Errorf("no state folder gave the machine database: %v", err)
	}
}

// machine.toml is in skein's config folder, and with none known it is no
// path at all, never one under the folder skein runs in.
//
// What it costs when this fails: a machine.toml in a project's own folder
// sets the machine's caps and slots.
func TestTheMachineFileIsInTheConfigFolderOrAnError(t *testing.T) {
	t.Parallel()
	if p, err := (Dirs{Config: "/cfg/skein"}).MachineFile(); err != nil || p != filepath.FromSlash("/cfg/skein/machine.toml") {
		t.Errorf("MachineFile() = %q, %v", p, err)
	}
	if p, err := (Dirs{State: "/s"}).MachineFile(); err == nil || p != "" {
		t.Errorf("no config folder gave %q, %v; want an error", p, err)
	}
}
