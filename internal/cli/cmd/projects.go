package cmd

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// fleetsRead is every fleet's counts and what needs a person, as the app's
// Fleets screen reads them.
func fleetsRead(ctx context.Context, d paths.Dirs) tui.World {
	s := appSource{d: d, here: func(string) bool { return false }}
	defer s.close()
	return s.read(ctx, true)
}

// Projects lists what needs a person in every fleet, the oldest first, and
// then each fleet skein knows by its count line and its roster; one whose
// roster can no longer be read says so (#185). It changes nothing.
func Projects(ctx context.Context, d paths.Dirs) int {
	ps, err := projectscope.Projects(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the list of fleets: %v", err))
	}
	if len(ps) == 0 {
		return ui.End(ui.NeedsYou("skein knows no fleet yet", names.Expand(names.Tool+" {init} in a repo's folder")))
	}
	sayFleets(ps, fleetsRead(ctx, d))
	if n := dead(ps); n > 0 {
		return ui.End(ui.NeedsYou(plural(n, "fleet has", "fleets have")+" a roster that cannot be read", names.Tool+" "+names.Forget+" <name>"))
	}
	return 0
}

// sayFleets prints w's needs, then each of ps.
func sayFleets(ps []projectscope.Project, w tui.World) {
	for _, n := range w.Needs {
		who := n.Fleet
		if n.Agent != "" {
			who += "/" + n.Agent
		}
		since := "since when is unread"
		if n.Since != nil {
			since = agoWords(fleetNow().Sub(*n.Since))
		}
		con.Log("%s %s  %s", con.Column(who, 24), con.Attn(n.Reason), con.Note(since))
	}
	if len(w.Needs) > 0 {
		con.Log("")
	}
	for _, p := range ps {
		con.Log("%s", projectLine(p, w.Fleets))
	}
}

// projectLine is p as one line: its name, its count line from read, and its
// roster; or, where the roster does not open, its state and why.
func projectLine(p projectscope.Project, read []tui.Fleet) string {
	name := con.Column(p.Name, 16)
	if p.Status != projectscope.OK {
		line := fmt.Sprintf("%s %s  %s", name, p.Status, p.File)
		if p.Err != nil {
			line += "  " + p.Err.Error()
		}
		return line
	}
	says := "counts unread"
	for _, f := range read {
		switch {
		case f.Name != p.Name:
			continue
		case !f.Read && f.Why != "":
			says += ": " + f.Why
		case f.Read:
			says = contract.Count{Running: f.Running, Queued: f.Queued, Off: f.Off, Down: f.Down, Unread: f.Unread, NeedsYou: f.NeedsYou}.Line()
		}
		if f.Keeps == tui.KeepsStopped {
			says += fmt.Sprintf(" · its queued agents don't start: what starts them ended %d times", f.Ends)
		}
	}
	return name + " " + says + "  " + con.Note(p.File)
}

// dead is how many of ps are registered and cannot be run: a roster that is
// gone, unreadable or renamed. An unregistered spool is not one.
func dead(ps []projectscope.Project) int {
	n := 0
	for _, p := range ps {
		if p.Status == projectscope.Missing || p.Status == projectscope.Unreadable || p.Status == projectscope.Renamed {
			n++
		}
	}
	return n
}

// ProjectsForget drops name from the registry. Its roster and its state are
// left as they are. It is refused while an agent of it runs or may.
func ProjectsForget(ctx context.Context, d paths.Dirs, name string) int {
	entries, err := registry.Read(d) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the list of fleets: %v", err))
	}
	e, ok := registry.Find(entries, name)
	if !ok {
		return ending.As(ending.Usage, ui.End(ui.Refused(name+" is not a registered fleet: "+names.Tool+" "+names.Fleets+" lists them")))
	}
	if code := forgetsNoneRunning(ctx, d, e); code != 0 {
		return code
	}
	con.Change("forget %s  its roster, state and spool stay where they are", name)
	if con.DryRun() {
		return dryRan("nothing written")
	}
	if _, err := registry.Forget(d, name); err != nil { //nolint:contextcheck // the registry bounds its own wait on the Engine
		return ending.As(ending.Failed, ui.Die("could not write the list of fleets: %v", err))
	}
	return ui.End(ui.Done("forgot " + name))
}

// forgetsNoneRunning refuses to drop e's fleet while an agent of it runs, or
// may, naming each: off the list, nothing would look after it. A fleet whose
// file is gone or names another fleet has no agents to read, and dropping it is
// the way to be rid of it.
func forgetsNoneRunning(ctx context.Context, d paths.Dirs, e registry.Entry) int {
	ps, err := projectscope.Registered(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the list of fleets: %v", err))
	}
	if slices.ContainsFunc(ps, func(p projectscope.Project) bool {
		return p.Name == e.Name && (p.Status == projectscope.Missing || p.Status == projectscope.Renamed)
	}) {
		return 0
	}
	f := spec.EngineFleet{Name: e.Name, File: e.File}
	var owned []spec.EngineFleet
	if EngineDoor != nil && d.State != "" {
		if kept, err := EngineDoor(d.State).Fleets(ctx); err == nil {
			owned = kept.Fleets // unread, f is read as one the Engine does not keep
		}
	}
	busy, blind, code := agentsRunning(ctx, d, owned, []spec.EngineFleet{f}, e.Name+" was not dropped")
	if code != 0 || len(busy)+len(blind) == 0 {
		return code
	}
	why := blindWords(blind)
	if len(busy) > 0 {
		why = plural(sayRunning(busy), "agent runs", "agents run") + ". Stop what runs first: " + names.Expand(names.Tool+" {down} --fleet "+e.Name)
	}
	return ending.As(ending.Refused, ui.End(ui.Refused(e.Name+" was not dropped: "+why).Because(reasons.CauseAgentsRunning)))
}
