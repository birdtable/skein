package cmd

// prune: what of the project's agents' folders in skein's state may go. A roster agent's scratch untouched for [disk] scratch_days goes,
// and the whole folder of an agent no roster names; nothing that holds
// work no remote has, nor a live agent's folder (R3). It names
// what goes, what stays and why, then asks.

import (
	"context"
	"fmt"
	"slices"
	"time"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// PruneOptions are prune's arguments.
type PruneOptions struct{ File string }

// Prune plans the project's agents' folders, and deletes what the plan says
// goes. The root asks first (AskFirst). An agent's is refused.
func Prune(o PruneOptions) int {
	if code := refuseFlagForAgent(context.Background(), "a prune"); code != 0 { //nolint:forbidigo // the command has no context of its own, as below
		return code
	}
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	sessionAlive := statusRead{dirs: d}.sessionAlive
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	f := t.Formation
	items, err := prune.ForRoster(context.Background(), pruneDeps(d, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path()}, machineOf(t.Machine).ScratchAfter(), sessionAlive(f), declaredIn(t))) //nolint:forbidigo // the command has no context of its own, as on main (the line only takes the run's Dirs)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the agents' folders: %v", err))
	}
	if n := planPrune(con, items); n == 0 {
		return ui.End(ui.Done("nothing to prune"))
	}
	if con.DryRun() {
		con.Info("%s would be freed", sizeOf(freed(items)))
		return dryRan("nothing deleted")
	}
	return applyPrune(items)
}

// freed is the bytes of what goes.
func freed(items []prune.Item) int64 {
	var n int64
	for _, it := range items {
		if it.Delete {
			n += it.Bytes
		}
	}
	return n
}

// pruneDeps are what a plan over the roster is handed: skein's folders, of, its project, its
// home as skein.toml sets it and its file, [disk] scratch_days, alive, the runtime's
// reading of whether a session runs, and named, whether the roster names an agent.
func pruneDeps(d paths.Dirs, of prune.Deps, after time.Duration, alive func(context.Context, string, string) (bool, string), named func(string) bool) prune.Deps {
	of.Registry, of.Dirs, of.After, of.Alive, of.Named, of.Git, of.Now = doctor.Registry{}, d, after, alive, named, GitRead, fleetNow()
	return of
}

// pruneSaid is remove's prune of agent's folder in skein's state, as an
// orphan's: what a plan returns is said, and with apply deleted, once the
// roster no longer names it. It takes the plan's two results as they come.
func pruneSaid(agent string, apply bool) func([]prune.Item, error) {
	return func(items []prune.Item, err error) {
		if err != nil {
			con.Info("%s", con.Attn(fmt.Sprintf("%s's folder in skein's state could not be read, so it stays: %v", agent, err)))
			return
		}
		planPrune(con, items)
		if apply {
			for _, err := range prune.Apply(items) {
				con.Info("%s", con.Attn("not deleted: "+err.Error()))
			}
		}
	}
}

// pruneStopped is a clean stop's prune of s's agent's scratch untouched for
// [disk] scratch_days: what goes is said and deleted, and what stays is
// left unsaid, as the stop's business is the stop. A stop that
// did not stand down prunes nothing. That s itself is gone is the stop's own
// reading, R3's, stood down clean and pushed, then closed, which a fresh read
// of the list, still holding s as its process exits, would not say. Whether
// another session works in the folder is read afresh, once something would
// go, and all of it stays for one that does or may.
//
// Where the fleet's rounds run in this process the prune is theirs to start
// beside them (pruneClosed): the walk takes minutes in a large folder, and a
// close holds the fleet's turn, or its Commands, for as long as it lasts.
func pruneStopped(ctx context.Context, fl *crew, s loop.Stopping, stood bool) {
	if !stood {
		return
	}
	f := fl.Roster
	if loop.HandClosed(f.Project, s, fl.Tree) {
		con.Info("%s", con.Note(s.Name+"'s old scratch is pruned beside the rounds"))
		return
	}
	items, err := prune.ForStopped(ctx, s.Name, stoppedDeps(fl.Dirs, fl.Tree))
	if err != nil {
		return // the stop stands; skein prune says what could not be read
	}
	items = slices.DeleteFunc(items, func(it prune.Item) bool { return !it.Delete })
	if len(items) == 0 {
		return
	}
	if runs, why := (statusRead{dirs: fl.Dirs}).aliveBut(ctx, f, s.Name, s.Dir, closedSession{ID: s.Session, PID: s.PID}); runs || why != "" {
		return
	}
	planPrune(con, items)
	for _, err := range prune.Apply(items) {
		con.Info("%s", con.Attn("not deleted: "+err.Error()))
	}
}

// stoppedDeps are what the plan over an agent of t that a stop closed is
// handed: that the agent is gone is the stop's own reading.
func stoppedDeps(d paths.Dirs, t *roster.Tree) prune.Deps {
	f, closed := t.Formation, func(context.Context, string, string) (bool, string) { return false, "" }
	return pruneDeps(d, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path()}, machineOf(t.Machine).ScratchAfter(), closed, declaredIn(t))
}

// planPrune says each item on to, and is how many go.
func planPrune(to *look.Session, items []prune.Item) int {
	n, held := 0, 0
	for _, it := range items {
		held += it.Held
		what := weighed(it)
		if it.Delete {
			n++
			to.Change("delete %s  %s: %s", ui.Name(it.Path), what, it.Why)
			continue
		}
		to.Info("keep %s  %s", ui.Name(it.Path), it.Why)
	}
	if held > 0 {
		to.Info("kept for commits no remote holds: %s; prune never deletes such a commit, so push it or delete the folder yourself", plural(held, "repository", "repositories"))
	}
	return n
}

// weighed is it's size and when it was last touched.
func weighed(it prune.Item) string {
	size := sizeOf(it.Bytes)
	if it.About {
		size = "about " + size
	}
	return fmt.Sprintf("%s, last touched %s", size, it.Touched.UTC().Format("2 Jan 15:04Z"))
}

// applyPrune deletes what goes, and says what was freed and what could not
// be deleted.
func applyPrune(items []prune.Item) int {
	if errs := prune.Apply(items); len(errs) > 0 {
		for _, err := range errs {
			con.Info("%s", con.Attn("not deleted: "+err.Error()))
		}
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s could not be deleted", plural(len(errs), "folder", "folders")))))
	}
	return ui.End(ui.Done("pruned, " + sizeOf(freed(items)) + " freed"))
}
