package cmd

// A watch that runs another skein than the installed one: a
// foreground watch keeps the binary it started with after an upgrade, so
// two binaries decided starts in one project and nothing said so. The watch
// records its binary and build in its lock; each round it says once when it
// is not the installed skein, and doctor and status name it.

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// thisWatch is what a watch records of itself in its lock.
func thisWatch(project string) plan.Watching {
	return plan.Watching{Binary: resolved(skeinPath()), Build: thisBuild.String(), Service: underService(project)}
}

// watchStale is why the watch held is not the installed skein, "" when it is
// or a lock from before locks named their binary can't say: another binary than the installed
// one, its own binary changed since it started, or, read by the installed
// skein, another build than this one.
func watchStale(d paths.Dirs, held plan.Watching) string {
	if held.Binary == "" {
		return ""
	}
	installed, from := installedSkein(d)
	bin := resolved(held.Binary)
	if bin != installed {
		return fmt.Sprintf("runs skein %s from %s, and the installed skein is %s (named by %s)", held.Build, held.Binary, installed, from)
	}
	if at, ok := machine.Modified(bin); ok && at.After(held.Since) {
		return fmt.Sprintf("runs skein %s, and %s has changed since it started, at %s", held.Build, bin, at.UTC().Format("2006-01-02 15:04Z"))
	}
	if self := resolved(skeinPath()); self == installed && held.Build != "" && held.Build != thisBuild.String() {
		return fmt.Sprintf("runs skein %s, and the installed skein is %s", held.Build, thisBuild.String())
	}
	return ""
}

// watchStaleLine is project's word on its watch held, "" when it runs the
// installed skein: by its pid, why, and the one step that restarts it. A
// watch launchd or systemd runs is run again by up --apply --watch
// (launchd.go's stale), a foreground one only by a person.
func watchStaleLine(d paths.Dirs, project string, held plan.Watching) string {
	why := watchStale(d, held)
	if why == "" {
		return ""
	}
	step := "stop it where it runs (^C) and start it again: " + names.Expand(names.Tool+" {up} --apply --watch --foreground")
	if held.Service {
		step = names.Expand(names.Tool+" {up} --apply --watch") + " from the installed skein runs it again"
	}
	return fmt.Sprintf("%s's watch (pid %d) %s: restart it: %s", project, held.PID, why, step)
}

// rosterWatchStale is watchStaleLine for the running watch of the roster at
// file, "" when none runs, it runs the installed skein, or the roster does
// not load.
func rosterWatchStale(d paths.Dirs, file string) string {
	t := loadedRoster(d, file)
	if t == nil {
		return ""
	}
	held, ok := watching(d, t.Formation.Project)
	if !ok {
		return ""
	}
	return watchStaleLine(d, t.Formation.Project, held)
}

// staleWatchWarnings is doctor's: rosterWatchStale's line, or none.
func staleWatchWarnings(d paths.Dirs, file string) []string {
	if line := rosterWatchStale(d, file); line != "" {
		return []string{line}
	}
	return nil
}
