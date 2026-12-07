package cmd

// What a launcher made for agents the roster no longer declares, and the
// agents whose workspace stands in another layout than their config's: setup
// names each and, with --apply, archives the orphans and moves the idle
// agents; remove archives the removed agent's, and doctor names them. A
// launcher that makes nothing has neither.

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// declaredIn is whether t declares an agent of that name: one of its agents,
// or an instance of one of its kinds.
func declaredIn(t *config.Tree) func(string) bool {
	agents, kinds := t.Agents(), t.Kinds()
	return func(name string) bool {
		if slices.Contains(agents, name) {
			return true
		}
		m := instanceName.FindStringSubmatch(name)
		return m != nil && slices.Contains(kinds, m[1])
	}
}

// orphansOf are what t's launchers made for agents declared says are gone,
// and the launcher that archives them.
func orphansOf(ctx context.Context, d paths.Dirs, t *config.Tree, declared func(string) bool) ([]spec.Orphan, spec.Launcher, error) {
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, nil, err
	}
	found, err := lifecycle.Orphans(ctx, l, t.Formation.Project, declared)
	return found, l, err
}

// planOrphan says what happens to o: archived, or left and why.
func planOrphan(o spec.Orphan) {
	if o.Kept != "" {
		con.Info("%s", con.Attn(keptLine(o.Name, o.Kept)))
		return
	}
	con.Change("archive %s  the %s workspace of %s, who is not in the roster", o.Name, o.Launcher, o.Agent)
}

// keptLine is what happens to a workspace skein leaves, and why.
func keptLine(name, why string) string {
	return fmt.Sprintf("kept %s: %s, so it is left for a person", name, why)
}

// whose is o's agent, or what stands for none.
func whose(o spec.Orphan) string {
	if o.Agent == "" {
		return "no agent"
	}
	return o.Agent
}

// archiveOrphans archives each of found that is not Kept, and says what failed:
// a failure leaves that one for a person, and the rest go on.
func archiveOrphans(ctx context.Context, l spec.Launcher, project string, found []spec.Orphan) (failed []string) {
	for _, o := range found {
		if o.Kept != "" {
			continue
		}
		if err := lifecycle.ArchiveOrphan(ctx, l, project, o); err != nil {
			failed = append(failed, fmt.Sprintf("%s's workspace %s is left: %v", whose(o), o.Name, err))
		}
	}
	return failed
}

// movesOf are the agents of t whose workspace stands in another layout than
// their config now gives them, and the launcher that moves them.
func movesOf(ctx context.Context, d paths.Dirs, t *config.Tree) ([]spec.Move, spec.Launcher, error) {
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, nil, err
	}
	found, err := lifecycle.Moves(ctx, l, t.Formation.Project, t.Agents())
	return found, l, err
}

// planMove says what happens to m: moved now, or at the agent's next start.
func planMove(m spec.Move) {
	if m.Live {
		why := m.Held
		if why == "" {
			why = "it runs now"
		}
		con.Info("move %s  %s → %s at its next start: %s, and its %s workspace is archived then", m.Agent, m.From, m.To, why, m.From)
		return
	}
	con.Change("move %s  %s → %s: its %s workspace %s is archived, and its next start makes the %s one", m.Agent, m.From, m.To, m.From, m.Name, m.To)
}

// applyMoves moves each of found that is idle, and says what failed.
func applyMoves(ctx context.Context, l spec.Launcher, project string, found []spec.Move) (failed []string) {
	for _, m := range found {
		if m.Live {
			continue
		}
		if err := lifecycle.MoveOne(ctx, l, project, m); err != nil {
			failed = append(failed, fmt.Sprintf("%s stays in %s: %v", m.Agent, m.From, err))
		}
	}
	return failed
}

// moves prints fl's moves, before its plan, and returns them; one that
// can't be read is said, and none is moved.
func (fl *crew) moves(ctx context.Context) []spec.Move {
	found, err := lifecycle.Moves(ctx, fl.Launcher, fl.Roster.Project, fl.Tree.Agents())
	if err != nil {
		con.Info("%s", con.Attn("which agents change layout could not be read, so none is moved: "+err.Error()))
		return nil
	}
	for _, m := range found {
		planMove(m)
	}
	return found
}
