package guard

// How the fleets on one machine share its fixed count of places: first come,
// first served, each fleet keeping its floor. A pure function of what it is
// handed.

// Places is a machine's places and how the fleets stand in them. Floors and
// Held are by fleet; a fleet in neither has no floor and holds nothing.
type Places struct {
	Total        int
	Floors, Held map[string]int
}

// Take is whether fleet may take one more place now, and kept: how many
// places the other fleets' floors still hold back from it. A fleet below its
// floor takes any free place. At or above it, it takes one only while more
// are free than kept, whether or not those other fleets run anything. Take
// asks nothing back: a fleet over the rest's floors keeps what it holds.
func (p Places) Take(fleet string) (ok bool, kept int) {
	free := p.Total
	for _, n := range p.Held {
		free -= n
	}
	for other, floor := range p.Floors {
		if other != fleet {
			kept += max(0, floor-p.Held[other])
		}
	}
	if p.Held[fleet] < p.Floors[fleet] {
		return free > 0, kept
	}
	return free > kept, kept
}
