package paths

import (
	"errors"
	"testing"
)

// A name from the environment cannot reach outside the state folder, and
// the folders are where D2 and D19 put them.
//
// What it costs when this fails: a binding written over another project's,
// or anywhere a crafted SKEIN_AGENT points.
func TestABindingPathTakesOnlyRosterNames(t *testing.T) {
	t.Parallel()
	d := Dirs{Home: "/home/you", State: "/home/you/.local/state/skein"}
	for _, c := range [][2]string{{"acme", "../hub"}, {"../acme", "hub"}, {"acme", ""}, {"Acme", "hub"}, {"acme", "hub/x"}} {
		if _, err := d.Binding(c[0], c[1]); err == nil {
			t.Errorf("%q %q was given a path", c[0], c[1])
		}
		if _, err := d.Scratch(c[0], c[1]); err == nil {
			t.Errorf("%q %q was given a scratch folder", c[0], c[1])
		}
	}
	if p, err := d.Binding("acme", "hub"); err != nil || p != "/home/you/.local/state/skein/acme/agents/hub/session.json" {
		t.Errorf("%s %v", p, err)
	}
	if p, err := d.Scratch("acme", "hub"); err != nil || p != "/home/you/.local/state/skein/acme/agents/hub/scratch" {
		t.Errorf("%s %v", p, err)
	}
	// #3455: a state folder that was not read names no path, not one under
	// the working folder
	if p, err := (Dirs{}).Binding("acme", "hub"); !errors.Is(err, ErrNoState) {
		t.Errorf("no state folder gave %q, %v", p, err)
	}
}
