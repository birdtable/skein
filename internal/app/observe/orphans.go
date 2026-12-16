package observe

// The orphans detector: what a launcher made for agents the roster no
// longer declares, and the agents whose workspace stands in another
// layout than their config gives them. R2 lists such a workspace and
// leaves it alone; archiving or moving one is a write, and not this
// package's.

import (
	"context"
	"regexp"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// instance is a throwaway's name, which skein run gives an instance of a
// kind: the kind, a dash and four hex digits.
var instance = regexp.MustCompile(`^([a-z][a-z0-9-]*)-([0-9a-f]{4})$`)

// Declared is whether a roster of agents and kinds declares an agent of
// that name: one of its agents, or an instance of one of its kinds.
func Declared(agents, kinds []string) func(name string) bool {
	return func(name string) bool {
		if slices.Contains(agents, name) {
			return true
		}
		m := instance.FindStringSubmatch(name)
		return m != nil && slices.Contains(kinds, m[1])
	}
}

// Orphans are what l made in project for agents declared says are gone,
// and none for a launcher that leaves nothing behind. One whose agent
// declared names is never an orphan, whatever the launcher answered: an
// orphan is archived on setup's --apply, and a declared agent's
// workspace is not skein's to take.
func Orphans(ctx context.Context, l spec.Launcher, project string, declared func(string) bool) ([]spec.Orphan, error) {
	o, ok := spec.RoleOf[spec.Orphaner](l)
	if !ok {
		return nil, nil
	}
	found, err := o.Orphans(ctx, project, declared)
	return slices.DeleteFunc(found, func(o spec.Orphan) bool { return o.Agent != "" && declared(o.Agent) }), err
}

// Moves are project's agents whose workspace in l stands in another
// layout than their config now gives them, and none for a launcher whose
// workspaces have no layouts.
func Moves(ctx context.Context, l spec.Launcher, project string, agents []string) ([]spec.Move, error) {
	if mv, ok := spec.RoleOf[spec.Mover](l); ok {
		return mv.Moves(ctx, project, agents)
	}
	return nil, nil
}
