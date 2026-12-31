package cmd

// A fleet's rounds follow its starts and its stops. A start of the fleet, or
// of one of its agents, has the Engine own the fleet, whose worker then
// starts what waits for room and what falls. A stop or a pause that leaves no
// agent meant to run has the Engine let it go. No person sees either: a fleet
// owned is one with something running or queued, which status says already.

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ownDoor is the Engine's client where this command settles whether the
// Engine owns fl's fleet: a person's or an agent's own, not the worker's.
func ownDoor(ctx context.Context, fl *crew) spec.EngineDoor {
	if commandOf(ctx) != nil {
		return nil
	}
	return commandDoor(ctx, fl)
}

// ownFleet has the Engine own fl's fleet after a start of the whole of it:
// again where this shell's settings differ from the ones it was owned with.
// 0 when it is owned, or where this command settles nothing.
func ownFleet(ctx context.Context, fl *crew) int {
	if con.DryRun() || ownDoor(ctx, fl) == nil {
		return 0
	}
	list, err := fleets(fl.Dirs)
	if err != nil {
		return ownFailed(fl.Roster.Project, err)
	}
	return handOver(ctx, list, fl.asOwned())
}

// sayAfter says what follows a start of the fleet: whether the Engine comes
// back at a login, on a machine with no login service too.
func (fl *crew) sayAfter(ctx context.Context) {
	if ownDoor(ctx, fl) == nil {
		return
	}
	con.Info("%s", con.Note(atLoginLine(ctx)))
}

// startHeld starts the fleet's worker again where the Engine stopped running
// it, since a start's own work goes through that worker.
func startHeld(ctx context.Context, fl *crew) int {
	if ownDoor(ctx, fl) == nil {
		return 0
	}
	list, err := fleets(fl.Dirs)
	if err != nil {
		return ownFailed(fl.Roster.Project, err)
	}
	return handAgain(ctx, fl.Dirs.State, list, fl.asOwned())
}

// asOwned is fl's fleet as the Engine is asked to own it, with this shell's
// settings for its worker: what the shell has unset, its worker has too, and
// not the Engine's own, or it would refuse this shell's next command as one
// from another home (declined).
func (fl *crew) asOwned() spec.Fleet {
	return spec.Fleet{Name: fl.Roster.Project, File: rosterPath(fl.Roster), Env: engine.Unset(launchdEnv(fl.Dirs), carriedVars()...)}
}

// ownFailed ends a start whose fleet the Engine did not take on: what was
// started runs, and nothing starts it again.
func ownFailed(project string, err error) int {
	return ending.As(ending.Failed, ui.Die("the Engine does not look after %s, so an agent that falls or waits is not started again: %v", project, err))
}

// An askedFor is who a start that is not the whole fleet's was asked for: who
// names them in words, was is "was" or "were", and of is whether an agent is
// one of them.
type askedFor struct {
	who, was string
	of       func(name string) bool // nil for a start of the whole fleet
	// run is every agent a start of several names, nil for a start of one:
	// none is paused to make room for another, and none is said as left off.
	run []string
}

// wereWord is an askedFor's was, of more than one agent.
const wereWord = "were"

// oneAsked is a start asked for name alone.
func oneAsked(name string) askedFor {
	return askedFor{who: name, was: "was", of: func(n string) bool { return n == name }}
}

// asked is a start of name, said as the whole of the run it is one of.
func (fl *crew) asked(name string) askedFor {
	by := oneAsked(name)
	if len(fl.tree.run) > 1 {
		by.who, by.was, by.run = strings.Join(fl.tree.run, ", "), wereWord, fl.tree.run
	}
	return by
}

// An owning is what the start of a part of a fleet settles of it: list is the
// Engine's, nil where the fleet is owned already or this command settles
// nothing, off the agents the start leaves off, and late where the Engine is
// down until the start itself brings it up, so nothing is read yet.
type owning struct {
	list spec.FleetList
	off  []string
	late bool
}

// ownsWith is what a start of by settles, and says the agents it leaves
// off. The rounds of a fleet the Engine owns start every agent declared, and
// nobody asked for those: so where this start is what brings the fleet in,
// each one that is down and not waiting is left off. Agents of a fleet owned
// already are its rounds', as before.
func ownsWith(ctx context.Context, fl *crew, by askedFor) (owning, int) {
	if ownDoor(ctx, fl) == nil {
		return owning{}, 0
	}
	list, err := fleets(fl.Dirs)
	if err != nil {
		return owning{}, ownFailed(fl.Roster.Project, err)
	}
	have, err := list.Read(ctx)
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		if con.DryRun() {
			con.Info("%s", con.Note("the Engine isn't running, so whether it looks after "+fl.Roster.Project+" already is not read; if it does not, the agents nobody asked for stay off"))
		}
		return owning{late: true}, 0
	case err != nil:
		return owning{}, ownFailed(fl.Roster.Project, err)
	case slices.ContainsFunc(have, func(f spec.Fleet) bool { return f.Name == fl.Roster.Project }):
		return owning{}, 0
	}
	off, err := fl.notAsked(ctx, by.of)
	if err != nil {
		return owning{}, ending.As(ending.Failed, ui.Die("could not read who is stopped: %v", err))
	}
	said := slices.DeleteFunc(slices.Clone(off), func(n string) bool { return slices.Contains(by.run, n) })
	if len(said) > 0 {
		con.Info("%s", con.Note("only "+by.who+" "+by.was+" asked for; left off: "+strings.Join(said, ", ")+"; "+names.Expand(names.Tool+" {up}")+" starts the whole fleet"))
	}
	return owning{list: list, off: off}, 0
}

// untaken is whether a start that ended on code did nothing: the Engine took
// none of it, or the fleet had moved, and its line says to run it again. One
// the Engine took and has not said is done goes on in the worker.
func untaken(code int) bool {
	e := ui.Ended.Load()
	return ending.KindOf(code) == ending.NotReady && e != nil && e.Reason() != "" && e.Reason() != reasons.CauseQueued
}

// after ends the start of name, which came to code, and has the Engine own
// fl's fleet where name now runs or waits for its start, or the worker is
// still at it.
func (o owning) after(ctx context.Context, fl *crew, name string, code int) int {
	if con.DryRun() || untaken(code) || code != 0 && ending.KindOf(code) != ending.NotReady && !fl.waits(name) {
		return code
	}
	return o.settle(ctx, fl, fl.asked(name), code)
}

// settle ends a start of by, which came to code, by having the Engine own
// fl's fleet, read first where the Engine was down until this start.
func (o owning) settle(ctx context.Context, fl *crew, by askedFor, code int) int {
	if o.late {
		var unread int
		if o, unread = ownsWith(ctx, fl, by); unread != 0 {
			return cmp.Or(code, unread)
		}
	}
	return cmp.Or(code, o.own(ctx, fl))
}

// ownsUp is what a fleet start settles, as the func that ends it on a code:
// the Engine owns the fleet, and where the start keeps to an agent's tree
// (fl.tree), as the start of one agent does, with everyone outside it who
// is down left off. Where what runs was not read (blind), nobody outside the
// tree is known to be down, so a tree's start hands the Engine nothing.
func ownsUp(ctx context.Context, fl *crew, blind bool) (end func(code int) int, code int) {
	switch {
	case fl.tree.of == nil:
		return func(code int) int { return cmp.Or(ownFleet(ctx, fl), code) }, 0
	case blind:
		return func(code int) int { return code }, 0
	}
	own, code := ownsWith(ctx, fl, fl.tree)
	return func(code int) int { return own.settle(ctx, fl, fl.tree, code) }, code
}

// waits is whether the ledger says name's start waits.
func (fl *crew) waits(name string) bool {
	holding, err := observe.Holds(fl.Dirs, fl.Roster.Project)
	if err != nil {
		return false
	}
	_, ok := holding(name)
	return ok
}

// own has the Engine own fl's fleet: the agents left off are held first, so
// no round starts one.
func (o owning) own(ctx context.Context, fl *crew) int {
	if o.list == nil {
		return 0
	}
	if len(o.off) > 0 {
		if err := holdsOf(fl.Dirs, fl.Roster.Project).HoldNotAsked(ctx, o.off, names.VerbStart, fleetNow()); err != nil {
			return ownFailed(fl.Roster.Project, err)
		}
	}
	if _, err := o.list.Hand(ctx, fl.asOwned()); err != nil {
		return ownFailed(fl.Roster.Project, err)
	}
	return 0
}

// notAsked is every agent but those of says that a round would start though
// nobody asked for it: declared to run, held by nothing, down and not waiting for a
// start. One that fell was asked for, and one whose state is unread may run.
func (fl *crew) notAsked(ctx context.Context, of func(name string) bool) ([]string, error) {
	holds, err := holdsOf(fl.Dirs, fl.Roster.Project).ReadStoppedIn(ctx)
	if err != nil {
		return nil, err
	}
	var off []string
	for _, a := range fl.Agents {
		declared, ok := fl.Roster.Agent(a.Name)
		_, held := holds[a.Name]
		o := fl.World.Observed[a.Name]
		if of(a.Name) || !ok || a.Instance || a.Adopted || declared.OnDemand() || held || !fl.World.Since[a.Name].IsZero() || mayRun(o) || o.State == contract.StoppedUnexpectedly {
			continue
		}
		off = append(off, a.Name)
	}
	return off, nil
}

// meantToRun is whether an agent of fl runs or is to be started by a round:
// queued, fallen or declared to run, with no hold. down are the agents this
// command put down, which the launcher may list a moment longer.
func (fl *crew) meantToRun(down []string) bool {
	return slices.ContainsFunc(fl.Agents, func(a plan.Agent) bool {
		put := slices.Contains(down, a.Name)
		switch {
		case !put && mayRun(fl.World.Observed[a.Name]):
			return true
		case a.Instance || a.Stopped != "":
			return false
		case a.OnDemand:
			return a.Relinking || a.Held > 0 || a.HeldUnread != "" || !put && !fl.World.Since[a.Name].IsZero()
		}
		return !put && !a.Adopted
	})
}

// letGo has the Engine let fl's fleet go where down, which this command put
// down or would, leaves no agent meant to run, and it owns the fleet: a dry
// run says so. What runs is read again first, and unread leaves the fleet
// owned. An Engine that is down owns nothing, and is not started for this.
func (fl *crew) letGo(ctx context.Context, down []string) {
	door := ownDoor(ctx, fl)
	if door == nil {
		return
	}
	project := fl.Roster.Project
	have, err := door.Fleets(ctx)
	if errors.Is(err, spec.ErrEngineDown) || err == nil && !slices.ContainsFunc(have.Fleets, func(f spec.EngineFleet) bool { return f.Name == project }) {
		return
	}
	if err == nil {
		if !con.DryRun() {
			fl.read(ctx)
		}
		if fl.World.Unread != "" || fl.World.NoList != "" || fl.meantToRun(down) {
			return
		}
		if con.DryRun() {
			con.Change("end the Engine's rounds of %s  no agent of it is left to run", project)
			return
		}
		_, err = door.LetGo(ctx, project)
	}
	if err != nil && !errors.Is(err, spec.ErrEngineNotOwned) && !errors.Is(err, spec.ErrEngineDown) {
		con.Info("%s", con.Attn("the Engine was not told that no agent of "+project+" is left to run, so it goes on looking: "+err.Error()))
	}
}
