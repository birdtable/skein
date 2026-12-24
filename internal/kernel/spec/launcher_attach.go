package spec

import (
	"context"
	"io"
)

// A Terminal is a person's own: what they type, what they see, and where a
// program under it says what went wrong.
type Terminal struct {
	In       io.Reader
	Out, Err io.Writer
}

// An Attacher is a launcher that takes a person into a session it holds. One
// that is none (a remote machine's) is reached by the line its Open names.
type Attacher interface {
	// Back is how a person at h's session comes back from it, said before
	// they go in: "ctrl+b, then d". "" is a launcher that shows the session
	// in a window of its own, so there is nothing to come back from.
	Back(ctx context.Context, h Handle) string
	// Attach takes the person at t into h and returns once they have left
	// it, or at once where Back is "". The session runs on.
	Attach(ctx context.Context, h Handle, t Terminal) error
}

// A Holder is several launchers as one: Holder is the one h's handle names.
type Holder interface {
	Holder(h Handle) (Launcher, error)
}

// AttacherOf is the launcher that holds h as an Attacher, looked for behind
// l where l is several, and false where it is none.
func AttacherOf(l Launcher, h Handle) (Attacher, bool) {
	if m, ok := RoleOf[Holder](l); ok {
		one, err := m.Holder(h)
		if err != nil {
			return nil, false
		}
		l = one
	}
	return RoleOf[Attacher](l)
}

// A Shower is an Attacher that shows a session in a window of its own and can
// name where in it: "workspace acme-hub, tab hub". "" where it can't.
type Shower interface {
	Shown(h Handle) string
}

// ShownAt is where in's own window shows h, "" for an Attacher that is no
// Shower.
func ShownAt(in Attacher, h Handle) string {
	if s, ok := in.(Shower); ok {
		return s.Shown(h)
	}
	return ""
}
