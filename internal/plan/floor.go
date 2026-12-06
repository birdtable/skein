package plan

import (
	"cmp"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/roster/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/floor"
)

// FloorValues are the policy floor's values for a roster that does, or does
// not, keep the runtime's bypass allowed: allowed only where an agent of it
// runs in bypassPermissions, as Class reads its mode (#1859).
func FloorValues(allowBypass bool) floor.Values { return contract.FloorOf(allowBypass).Values }

// A PolicyFloor is a roster's policy floor on one system (D7,
// #1859), as doctor shows it and setup writes it: the admin location of its
// runtime's managed file, "" where the runtime names none there; the agents
// in bypassPermissions, which keep bypass allowed; the file; whether
// machine.toml's [floor] write lets setup write it (operator, 6 Dec: off
// unless a machine turns it on); and the runtime's writer, which never
// raises its rights (R6).
type PolicyFloor struct {
	Path    string             `json:"path"`
	Bypass  []string           `json:"bypass,omitempty"`
	Content string             `json:"content"`
	Writes  bool               `json:"writes,omitempty"`
	Writer  spec.FloorRenderer `json:"-"`
}

// RosterFloor is t's floor on goos (a GOOS name), writes being machine.toml's
// [floor] write, or nil where its runtime, the first an agent of t names,
// keeps no managed file. An agent whose config can't be resolved names no
// runtime and keeps nothing allowed.
func RosterFloor(t *config.Tree, goos string, writes bool) *PolicyFloor {
	f, runtime := &PolicyFloor{Writes: writes}, ""
	for _, a := range t.Agents() {
		if e, err := t.Resolve(a); err == nil {
			runtime = cmp.Or(runtime, e.Runtime)
			if Class(e.Mode) == ClassBypass {
				f.Bypass = append(f.Bypass, a)
			}
		}
	}
	r := spec.Wired.Runtime(runtime).Floor
	if r == nil {
		return nil
	}
	f.Path, f.Content, f.Writer = r.ManagedAt(goos), string(r.ManagedFile(FloorValues(len(f.Bypass) > 0))), r
	return f
}

// Where is the floor's line: where its managed file goes and who writes it,
// setup being the line that writes it where [floor] write allows.
func (f *PolicyFloor) Where(setup string) string {
	switch {
	case f.Path == "":
		return "skein writes none: the runtime names no admin location for it on this system; the file below is a person's to place"
	case f.Writes:
		return setup + " writes the file below at " + f.Path + ", as machine.toml's [floor] write allows"
	}
	return "skein writes none: a person installs the file below as admin at " + f.Path
}
