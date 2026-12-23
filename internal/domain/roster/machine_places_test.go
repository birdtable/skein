package roster

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: floors on a machine with no cap key share the
// wrong count of places, or none.
func TestPlacesAndFloorsFit(t *testing.T) {
	t.Parallel()
	four := 4
	reads := func(spec.DeriveRule) spec.Derived { return spec.Derived{Cap: &four} }
	unread := func(spec.DeriveRule) spec.Derived { return spec.Derived{Unread: "no memory"} }
	floors := func(n int) map[string]FleetRoom { return map[string]FleetRoom{"acme": {Floor: n}} }
	nine := 9
	for _, c := range []struct {
		name   string
		cfg    Machine
		derive func(spec.DeriveRule) spec.Derived
		places int // 0 for none
		refuse string
	}{
		{"no cap and no floor is no places", Machine{}, reads, 0, ""},
		{"a floor of 0 derives nothing", Machine{Fleets: floors(0)}, reads, 0, ""},
		{"a written cap is the places", Machine{Cap: &nine, Fleets: floors(3)}, unread, 9, ""},
		{"floors with no cap take the derived one", Machine{Fleets: floors(4)}, reads, 4, ""},
		{"floors past the derived cap", Machine{Fleets: floors(5)}, reads, 4, "add up to 5"},
		{"a cap that cannot be derived", Machine{Fleets: floors(1)}, unread, 0, "no memory"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := 0
			if p, _ := c.cfg.places(c.derive); p != nil {
				got = *p
			}
			if got != c.places {
				t.Errorf("places %d, want %d", got, c.places)
			}
			err := c.cfg.FloorsFit(c.derive)
			if (c.refuse == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.refuse) {
				t.Errorf("fit: %v, want %q", err, c.refuse)
			}
		})
	}
}
