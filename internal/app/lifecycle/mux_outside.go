package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Outside is every launcher's sessions skein did not start, the project's
// launcher first. One this build does not run holds none. Where
// one is unread the rest are still listed and the error names it, wrapping
// spec.ErrOutsideUnread: the list is then partial, never read as whole.
func (m *Mux) Outside(ctx context.Context, project string) ([]spec.Outside, error) {
	var all []spec.Outside
	var unread []error
	for _, n := range m.Names() {
		outs, err := m.By[n].Outside(ctx, project)
		switch {
		case errors.Is(err, spec.ErrNotRun), errors.Is(err, spec.ErrNotBuilt):
			continue
		case errors.Is(err, spec.ErrOutsideUnread):
			unread = append(unread, err)
			continue
		case err != nil:
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		all = append(all, outs...)
	}
	return all, errors.Join(unread...)
}
