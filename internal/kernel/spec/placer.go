package spec

// The Placer slot (review H6): which host a run goes to. The core
// calls it and compiles without a filler; domain/placement fills it through the seam, and
// without one the default stands, which is this controller. Interface only: no adapter.

// A Run is what a placer is asked to place: the agent's name in its project and the kind it
// is an instance of. Nothing about how it will run, which is the launcher's.
type Run struct {
	Project string
	Agent   string
	Kind    string
}

// A Host is one place a run can go, by the name the person's config gives it. It is not the
// OS reading that Machine holds: a Host is a target, a Machine is what one reports.
type Host struct {
	Name string
}

// A Placer chooses the host a run goes to from those on offer.
type Placer interface {
	// Place returns the host the run goes to, one of the hosts it was given.
	Place(run Run, hosts []Host) Host
}
