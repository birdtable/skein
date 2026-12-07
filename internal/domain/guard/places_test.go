package guard

import "testing"

func TestPlacesTake(t *testing.T) {
	t.Parallel()
	type m = map[string]int
	for _, c := range []struct {
		name  string
		p     Places
		fleet string
		ok    bool
		kept  int
	}{
		{"no floors: first come takes a free place", Places{Total: 4, Held: m{"tidy": 3}}, "acme", true, 0},
		{"no floors: none free, none taken", Places{Total: 4, Held: m{"tidy": 4}}, "acme", false, 0},
		{"below its floor: takes the last place", Places{Total: 4, Floors: m{"acme": 2}, Held: m{"tidy": 3}}, "acme", true, 0},
		{"below its floor with none free: nothing is taken back", Places{Total: 4, Floors: m{"acme": 2}, Held: m{"tidy": 4}}, "acme", false, 0},
		{"another's unused floor is kept from a fleet with none", Places{Total: 4, Floors: m{"acme": 2}, Held: m{"tidy": 2}}, "tidy", false, 2},
		{"past another's floor, the rest is first come", Places{Total: 4, Floors: m{"acme": 2}, Held: m{"tidy": 1}}, "tidy", true, 2},
		{"a floor partly used keeps only the rest of it", Places{Total: 4, Floors: m{"acme": 2}, Held: m{"acme": 1, "tidy": 2}}, "tidy", false, 1},
		{"a floor filled keeps nothing more", Places{Total: 4, Floors: m{"acme": 2}, Held: m{"acme": 2, "tidy": 1}}, "tidy", true, 0},
		{"above its own floor: takes an unkept place", Places{Total: 4, Floors: m{"acme": 1}, Held: m{"acme": 2}}, "acme", true, 0},
		{"at its own floor: another's floor holds the last", Places{Total: 4, Floors: m{"acme": 2, "tidy": 2}, Held: m{"acme": 2}}, "acme", false, 2},
		{"floors past the places: below its floor is first come", Places{Total: 2, Floors: m{"acme": 2, "tidy": 2}, Held: m{"tidy": 1}}, "acme", true, 1},
		{"more held than places: none free", Places{Total: 2, Floors: m{"acme": 1}, Held: m{"tidy": 3}}, "acme", false, 0},
		{"no places: none taken", Places{Floors: m{"acme": 1}}, "acme", false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ok, kept := c.p.Take(c.fleet)
			if ok != c.ok || kept != c.kept {
				t.Errorf("Take(%q) = %v, %d; want %v, %d", c.fleet, ok, kept, c.ok, c.kept)
			}
		})
	}
}
