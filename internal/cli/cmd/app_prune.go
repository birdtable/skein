package cmd

// The app's Disk page: prune's own list, fleet by fleet, and its own command
// to delete it, so prune's rules decide what goes and who may say so. Keeping
// everything is the row selected.

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// A fleetPrune is one fleet's plan, or why it has none.
type fleetPrune struct {
	name, file string
	items      []prune.Item
	err        error
}

// pruneLines is every fleet's plan as the Disk page says it.
func (s *appSource) pruneLines(ctx context.Context) []tui.MacLine {
	projects, err := s.projects()
	if err != nil {
		return []tui.MacLine{{Text: "What prune would free is unread: " + cause(err)}}
	}
	plans := make([]fleetPrune, 0, len(projects))
	for _, p := range projects {
		items, err := s.plan(ctx, p)
		plans = append(plans, fleetPrune{name: p.Name, file: p.File, items: items, err: err})
	}
	return prunePage(plans, s.d.Tilde)
}

// plan is what skein prune would plan for p.
func (s *appSource) plan(ctx context.Context, p projectscope.Project) ([]prune.Item, error) {
	t, _, err := treeOr(s.d, p.File, rostertree.Load) //nolint:contextcheck // a load reads files and takes no context
	if err != nil {
		return nil, err
	}
	f := t.Formation
	return prune.ForRoster(ctx, pruneDeps(s.d, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path()},
		machineOf(t.Machine).ScratchAfter(), statusRead{dirs: s.d}.sessionAlive(f), declaredIn(t)))
}

// prunePage is the rows that choose, keeping everything first and a delete for
// each fleet with something to go, then every item of the plans. A plan that
// ended with an error offers no delete (R5).
func prunePage(plans []fleetPrune, shown func(string) string) []tui.MacLine {
	choices := []tui.MacLine{{Text: "Keep everything", Keep: true}}
	var list []tui.MacLine
	for _, p := range plans {
		list = append(list, tui.MacLine{}, tui.MacLine{Text: p.name, Head: true})
		if p.err != nil {
			list = append(list, tui.MacLine{Text: "unread: " + account.Pathless(p.err), Attn: true})
		}
		gone := 0
		for _, it := range p.items {
			if it.Delete {
				gone++
				list = append(list, tui.MacLine{Text: fmt.Sprintf("delete %s  %s: %s", shown(it.Path), weighed(it), it.Why)})
				continue
			}
			list = append(list, tui.MacLine{Text: fmt.Sprintf("keep %s  %s", shown(it.Path), it.Why), Dim: true})
		}
		switch {
		case gone > 0 && p.err == nil:
			choices = append(choices, tui.MacLine{
				Text: fmt.Sprintf("Delete %s in %s, %s", plural(gone, "item", "items"), p.name, sizeOf(freed(p.items))),
				Run:  append(names.Argv(names.Prune), "--yes", "--file", p.file),
			})
		case gone == 0 && p.err == nil:
			list = append(list, tui.MacLine{Text: "nothing to prune", Dim: true})
		}
	}
	return append(choices, list...)
}
