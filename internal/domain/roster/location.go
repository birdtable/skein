package roster

// The location rule (11.5): an agent's folders stay outside the protected
// ones. The check lives in internal/check/location; this file forwards it,
// so a caller outside roster, doctor's reading of a live worktree, asks the
// one definition.

import "github.com/birdtable/skein/internal/domain/roster/internal/check/location"

// A Place is one of an agent's folders, by the key that names it (dir,
// worktree, add_dirs), and its path.
type Place = location.Place

// A Protected is a folder no agent's folder may reach, by its name, such
// as the skein folder, and its path.
type Protected = location.Protected

// A LocationFinding is a place that reaches a protected folder, and the
// text that says how.
type LocationFinding = location.Finding

// CheckLocation is each place that is, holds or lies inside a protected
// folder, one finding a pair.
func CheckLocation(places []Place, protected []Protected) []LocationFinding {
	return location.Check(places, protected)
}
