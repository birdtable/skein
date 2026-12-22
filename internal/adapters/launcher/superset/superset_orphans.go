package superset

// Superset's orphans: a workspace skein made for an agent the
// roster no longer declares, as its own record says. The tag alone never
// makes a workspace skein's (a person can make one with skein's tag and
// name), so a tagged one with no record is named and left.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Orphans are project's workspaces whose agent declared says is gone, and
// its tagged workspaces skein has no record of making, sorted by name.
func (s *Launcher) Orphans(ctx context.Context, project string, declared func(string) bool) ([]spec.Orphan, error) {
	got, err := s.workspaces(ctx, project)
	if err != nil {
		return nil, err
	}
	recs, err := s.records(project)
	if err != nil {
		return nil, err
	}
	mine := map[string]string{} // workspace id to the agent skein made it for
	for agent, r := range recs {
		mine[r.Workspace] = agent
	}
	var out []spec.Orphan
	for _, id := range sortedKeys(got) {
		w := got[id]
		agent, made := mine[id]
		if made && declared(agent) {
			continue
		}
		if !made && declared(strings.TrimPrefix(w.Name, project+"-")) {
			continue // a person's workspace beside a declared agent's: not skein's to name
		}
		o := spec.Orphan{Launcher: s.Name(), Agent: agent, Key: id, Name: w.Name}
		if o.Kept, o.Live, err = s.kept(ctx, project, agent, recs[agent].Dir, w, made); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b spec.Orphan) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// stillRuns is why a workspace whose terminal has not exited is held.
const stillRuns = "a terminal still runs in it, as Superset's terminal list says"

// kept is why w, agent's, is a person's to archive, or "", and whether a
// source says it runs (held); dir is the folder agent's record names. Only
// a workspace named <project>-<agent> is archived: one renamed since is not
// skein's to clear any more.
func (s *Launcher) kept(ctx context.Context, project, agent, dir string, w workspace, made bool) (string, bool, error) {
	switch {
	case !made:
		return "it carries skein's tag, but skein did not make it", false, nil
	case w.Name != WorkspaceName(project, agent):
		return fmt.Sprintf("skein made it as %s, and it has been renamed since", WorkspaceName(project, agent)), false, nil
	case w.Type != "local" && w.Type != "session":
		return fmt.Sprintf("it is a %s workspace, whose folder an archive removes", w.Type), false, nil
	}
	return s.held(ctx, agent, dir, w.ID)
}

// ArchiveOrphan archives o through the layout that made it, and forgets
// its record, once it reads again as the orphan it was: still skein's,
// still no terminal running in it. A workspace Superset holds without
// skein's tag is outside skein, and is refused with ErrKept, untouched.
func (s *Launcher) ArchiveOrphan(ctx context.Context, project string, o spec.Orphan) error {
	return step.Act(ctx, func(ctx context.Context) error { return s.archiveOrphan(ctx, project, o) })
}

func (s *Launcher) archiveOrphan(ctx context.Context, project string, o spec.Orphan) error {
	if o.Kept != "" {
		return fmt.Errorf("%s: %s: %w", o.Name, o.Kept, spec.ErrKept)
	}
	got, err := s.workspaces(ctx, project)
	if err != nil {
		return err
	}
	w, ok := got[o.Key]
	if !ok {
		if out, err := s.isOutside(ctx, o.Key); err != nil {
			return err
		} else if out {
			return fmt.Errorf("%s: %s: %w", o.Name, outsideKept, spec.ErrKept)
		}
		return s.missing(project, o.Agent, o.Key)
	}
	recs, err := s.records(project)
	if err != nil {
		return err
	}
	rec, ok := recs[o.Agent]
	if !ok || rec.Workspace != o.Key {
		return fmt.Errorf("%s: skein's record of it changed since it was read: %w", o.Name, spec.ErrKept)
	}
	if why, _, err := s.kept(ctx, project, o.Agent, rec.Dir, w, true); err != nil {
		return err
	} else if why != "" {
		return fmt.Errorf("%s: %s: %w", o.Name, why, spec.ErrKept)
	}
	lay, err := layoutNamed(rec.layoutName())
	if err != nil {
		return err
	}
	if err := lay.Archive(ctx, s, project, o.Agent, w); err != nil {
		return err
	}
	return s.removeRecord(project, o.Agent, o.Key)
}

// outsideKept is why a workspace with no tag of skein's is left.
const outsideKept = "it carries no tag of skein's, so a person made it and a person archives it"

// isOutside is whether Superset holds a workspace id without skein's tag
// for any project: one the tagged listing left out but that is still there.
func (s *Launcher) isOutside(ctx context.Context, id string) (bool, error) {
	all, err := s.workspaces(ctx, "")
	if err != nil {
		return false, err
	}
	w, ok := all[id]
	return ok && !w.skeinTagged(), nil
}
