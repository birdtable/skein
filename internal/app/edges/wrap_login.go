package edges

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// errLoginUnread is a login that could not be read, as the Recorder takes
// it: a failed call, reason error. The reading itself is returned as it
// came, its own Detail saying why.
var errLoginUnread = errors.New("the login could not be read")

// WrapLogin returns a reader that calls read through r, one edge event per
// reading, its op "login" and its target the home's label, never its
// folder, and l, the login's row, which cmd/skein's wiring
// names, registered in Linked; it
// is an error only where Register refuses l. A reading that is Yes or No
// was read, and is ok; an Unread one failed. It holds no state of its own
// and changes no argument and no result (7.7 rule 10).
func WrapLogin(read func(label, dir string, def bool) access.Access, r *Recorder, l Link) (func(label, dir string, def bool) access.Access, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return func(label, dir string, def bool) (a access.Access) {
		//nolint:errcheck // its only error is errLoginUnread, which the reading's own Got and Detail say
		_ = r.Call(l.Adapter, "login", label, func() (Sent, error) {
			a = read(label, dir, def)
			if a.Got == spec.Unread {
				return Sent{}, errLoginUnread
			}
			return Sent{}, nil
		})
		return a
	}, nil
}
