package cmd

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Projects lists the fleets skein knows, with the roster each one names,
// and says which can no longer be read (#185). It changes nothing.
func Projects(d paths.Dirs) int {
	ps, err := registry.Projects(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the list of fleets: %v", err))
	}
	if len(ps) == 0 {
		return ui.End(ui.NeedsYou("skein knows no fleet yet", names.Expand(names.Tool+" {init} --apply in a repo's folder")))
	}
	for _, p := range ps {
		con.Log("%s", projectLine(p))
	}
	if n := dead(ps); n > 0 {
		return ui.End(ui.NeedsYou(plural(n, "fleet has", "fleets have")+" a roster that cannot be read", names.Tool+" "+names.Forget+" <name> --apply"))
	}
	return 0
}

// projectLine is p as one line: its name, its state and its roster.
func projectLine(p registry.Project) string {
	line := fmt.Sprintf("%-16s %-12s %s", p.Name, p.Status, p.File)
	if p.Status != registry.OK && p.Err != nil {
		line += "  " + p.Err.Error()
	}
	return line
}

// dead is how many of ps are registered and cannot be run: a roster that is
// gone, unreadable or renamed. An unregistered spool is not one.
func dead(ps []registry.Project) int {
	n := 0
	for _, p := range ps {
		if p.Status == registry.Missing || p.Status == registry.Unreadable || p.Status == registry.Renamed {
			n++
		}
	}
	return n
}

// ProjectsForget drops name from the registry. Its roster and its state are
// left as they are.
func ProjectsForget(d paths.Dirs, name string) int {
	entries, err := registry.Read(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the list of fleets: %v", err))
	}
	if _, ok := registry.Find(entries, name); !ok {
		return ending.As(ending.Usage, ui.End(ui.Refused(name+" is not a registered fleet: "+names.Tool+" "+names.Fleets+" lists them")))
	}
	con.Change("forget %s  its roster, state and spool stay where they are", name)
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Tool+" "+names.Forget+" "+name+" --apply")))
	}
	if _, err := registry.Forget(d, name); err != nil {
		return ending.As(ending.Failed, ui.Die("could not write the list of fleets: %v", err))
	}
	return ui.End(ui.Done("forgot " + name))
}
