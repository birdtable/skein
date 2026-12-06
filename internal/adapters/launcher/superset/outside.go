package superset

// The workspaces Superset holds that skein did not make:
// listed, and never archived, closed or typed into. A workspace with skein's
// label is not one of them, made by skein or not: the orphan sweep names
// those and keep the ones skein has no record of making.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Outside is every workspace in project's Superset project that carries no
// label of skein's, sorted by name. A session workspace is in no project,
// so it is never project's. Where Superset's projects or workspaces cannot
// be read it is ErrOutsideUnread and no list; read, and none, it is an
// empty list.
func (s *Launcher) Outside(ctx context.Context, project string) ([]spec.Outside, error) {
	pid, err := s.projectID(ctx, project)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(s.Name()), err)
	}
	all, err := s.workspaces(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(s.Name()), err)
	}
	out := []spec.Outside{}
	for _, id := range sortedKeys(all) {
		w := all[id]
		if w.ProjectID != pid || w.skeinTagged() {
			continue
		}
		name := w.Name
		if name == "" {
			name = w.ID
		}
		out = append(out, spec.Outside{Launcher: s.Name(), Key: w.ID, Name: name})
	}
	slices.SortStableFunc(out, func(a, b spec.Outside) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
