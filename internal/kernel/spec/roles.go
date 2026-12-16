package spec

// A launcher's optional roles through a wrapper: app/edges
// wraps each launcher so its calls are recorded, and the wrapper carries
// only Launcher's methods. A role (Router, WorkspaceProvider, Mover and
// the others) is asked of the launcher with RoleOf, which looks through
// each wrapper's Unwrap to the launcher underneath, so wrapping one never
// turns a role off, or on.

// An Unwrapper is a launcher that wraps another: Unwrap is the one
// underneath.
type Unwrapper interface {
	Unwrap() Launcher
}

// RoleOf is l as role T: l itself where it is one, else the first launcher
// below it, through each Unwrap, that is. false where none is. A wrapper
// that carries T's methods itself, to record them, is T only where the
// launcher underneath is, so wrapping a launcher never turns a role on
// either.
func RoleOf[T any](l Launcher) (T, bool) {
	var none T
	for l != nil {
		u, wraps := l.(Unwrapper)
		if t, ok := l.(T); ok {
			if !wraps {
				return t, true
			}
			if _, below := RoleOf[T](u.Unwrap()); below {
				return t, true
			}
			return none, false
		}
		if !wraps {
			break
		}
		l = u.Unwrap()
	}
	return none, false
}

// A OneAsker is a launcher whose ListAll is its List's own ask, over every
// project: List(p) is what ListAll holds labelled p and named for an agent,
// nothing more and nothing less. A round that reads both asks once and
// filters, the machine cap's count and the project's held sessions out of
// one list. A launcher whose List holds what ListAll leaves out (Superset's
// workspaces with no live terminal) is not one, and is asked twice.
type OneAsker interface { //nolint:iface // a role: tmux and the fake implement it and the round asks RoleOf for it, outside spec
	ListsAsOne()
}
