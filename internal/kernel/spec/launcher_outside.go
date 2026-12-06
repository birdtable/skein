package spec

// The Launcher's role for the sessions it hosts that skein did not start:
// a launcher lists them, and skein leaves them alone, since it starts only
// what the roster declares.

import (
	"context"
	"errors"
	"fmt"
)

// An Outside is one session a launcher holds that skein did not start: its
// launcher, the launcher's own key for it (a tmux session, a Superset
// workspace) and the name a person knows it by.
type Outside struct {
	Launcher string `json:"launcher"`
	Key      string `json:"key"`
	Name     string `json:"name"`
}

// Outsider is the Launcher's role for the sessions it hosts that skein did
// not start.
type Outsider interface {
	// Outside is every session the launcher holds for project that skein
	// did not start. Where it cannot say, it is ErrOutsideUnread and no
	// list: unread is never an empty list.
	Outside(ctx context.Context, project string) ([]Outside, error)
}

// ErrOutsideUnread is a launcher that could not say which sessions it holds
// that skein did not start.
var ErrOutsideUnread = errors.New("the sessions skein did not start are unread")

// ErrOutside is a handle to a session skein did not start: skein lists it
// and never closes, sends to or resumes it.
var ErrOutside = errors.New("skein did not start it, so it leaves it alone (R2)")

// OutsideUnread is launcher's ErrOutsideUnread, naming it.
func OutsideUnread(launcher string) error {
	return fmt.Errorf("%s: %w", launcher, ErrOutsideUnread)
}

// RefuseOutside is ErrOutside where h is one of outs, naming it, and nil
// where it is not.
func RefuseOutside(outs []Outside, h Handle) error {
	for _, o := range outs {
		if o.Launcher == h.Launcher && o.Key == h.Key {
			return fmt.Errorf("%s session %s: %w", o.Launcher, o.Name, ErrOutside)
		}
	}
	return nil
}
