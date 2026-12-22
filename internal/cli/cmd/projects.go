package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Projects lists the projects skein knows, with the roster each one names,
// and says which can no longer be read (#185). It changes nothing.
func Projects(d paths.Dirs) int {
	ps, err := registry.Projects(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the project registry: %v", err))
	}
	if len(ps) == 0 {
		return ui.End(ui.NeedsYou("skein knows no project yet", names.Expand(names.Tool+" {init} --project <name> --apply, or "+names.Tool+" projects add <name> <skein.toml> --apply")))
	}
	for _, p := range ps {
		con.Log("%s", projectLine(p))
	}
	if n := dead(ps); n > 0 {
		return ui.End(ui.NeedsYou(plural(n, "project has", "projects have")+" a roster that cannot be read", names.Tool+" projects forget <name> --apply"))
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

// ProjectsHint is the list of projects below the help of a bare skein, when
// skein knows any, for a person who ran it in no project's folder (#185).
func ProjectsHint(d paths.Dirs) {
	ps, err := registry.Projects(d)
	if err != nil || len(ps) == 0 {
		return
	}
	named := slices.ContainsFunc(fleetVars(), func(v fleetVar) bool { return v.value != "" })
	if _, err := os.Stat(formation.FileName); err == nil || named || os.Getenv("SKEIN_FILE") != "" { //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
		return
	}
	con.Log("")
	con.Log("registered projects (run a command on one with --project <name>):")
	for _, p := range ps {
		con.Log("  %s", projectLine(p))
	}
}

// ProjectsAdd registers the roster at file under name. A dry run says what it
// would write.
func ProjectsAdd(d paths.Dirs, name, file string) int {
	abs, err := filepath.Abs(file)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%v", err))
	}
	f, err := formation.Load(d, abs)
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%s", loadMessage(d, err)))
	}
	if f.Project != name {
		return ending.As(ending.Usage, ui.End(ui.Refused(fmt.Sprintf("%s names the project %s, not %s: register it under the name it holds", abs, f.Project, name))))
	}
	con.Change("register %s at %s", name, abs)
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Tool+" projects add "+name+" "+file+" --apply")))
	}
	wrote, err := registry.Register(d, name, abs, time.Now())
	if err != nil {
		return ending.As(ending.Refused, ui.End(ui.Refused(err.Error())))
	}
	if !wrote {
		return ui.End(ui.Done(name + " was registered at that file already"))
	}
	return ui.End(ui.Done("registered " + name))
}

// ProjectsForget drops name from the registry. Its roster and its state are
// left as they are.
func ProjectsForget(d paths.Dirs, name string) int {
	entries, err := registry.Read(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the project registry: %v", err))
	}
	if _, ok := registry.Find(entries, name); !ok {
		return ending.As(ending.Usage, ui.End(ui.Refused(name+" is not a registered project: "+names.Tool+" projects lists them")))
	}
	con.Change("forget %s  its roster, state and spool stay where they are", name)
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Tool+" projects forget "+name+" --apply")))
	}
	if _, err := registry.Forget(d, name); err != nil {
		return ending.As(ending.Failed, ui.Die("could not write the project registry: %v", err))
	}
	return ui.End(ui.Done("forgot " + name))
}
