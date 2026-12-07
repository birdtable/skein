package cmd

// The watch under the Engine: up --apply --watch hands its fleet to the
// Engine and writes the Engine's one launchd agent into
// ~/Library/LaunchAgents and loads it, so every fleet's watch runs in a
// worker of one process per user, which comes back at every login and after
// a crash, and a reboot needs no hand step. Each worker is a process of its
// own, so one fleet's crash stops only its own. down takes the fleet back,
// and the Engine with the last one; doctor says when it is not loaded or
// not running. A project's own unit from before the Engine is removed by
// up, down and setup.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	goruntime "runtime"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// launchdHere is whether this machine runs a watch under a login service:
// launchd on macOS, systemd's user manager on Linux (watchhost.go).
var launchdHere = goruntime.GOOS == "darwin" || systemdHere //nolint:gochecknoglobals,forbidigo // the machine's login service, which a test swaps

// Service is the watch's host, launchd here, as cmd/skein wires it (#781).
var Service spec.Service

// WatchLog takes the streams into a day log until restore: adapters/daylog (#3527).
var WatchLog func(path string) (restore func()) //nolint:gochecknoglobals // the binary's wiring, as Service
var launchd = func() spec.Service { return Service }

// crashFile, beside watch.log, holds the unit's own stdout and stderr (#3527).
const crashFile = "watch.crash.log"

// oldLabel is project's own watch unit from before the Engine, as the host
// names it: dev.skein.<project> under launchd. It is read only to find one
// and remove it.
func oldLabel(project string) string { return launchd().Label(project) }

// watchHere is whether up --apply --watch runs project's watch in this
// process: with --foreground, as the Engine's worker, or where no login
// service runs the Engine. Otherwise it hands the fleet to the Engine and
// returns.
func watchHere(foreground bool, project string) bool {
	return foreground || !launchdHere || underService(project)
}

// loadWatch is up --apply --watch from a person or an agent: the project's
// own unit from before the Engine removed, the fleet handed to the Engine,
// and the Engine's one unit installed through the host. A unit that
// changed replaces the one the host holds; the label taken from another
// file, as a plist made by hand, is removed first; an unchanged one is
// left, and run again when the binary is newer than the watch it runs or
// it does not run.
func loadWatch(ctx context.Context, fl *crew, this bool) int {
	if code := watchBinary(fl.Dirs, this); code != 0 {
		return code
	}
	project := fl.Roster.Project
	list, err := fleets(fl.Dirs)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not hand %s to the Engine: %v", project, err))
	}
	if code := dropOldUnit(ctx, project); code != 0 {
		return code
	}
	env := launchdEnv(fl.Dirs)
	if code := handOver(ctx, list, spec.Fleet{Name: project, File: rosterPath(fl.Roster), Env: env}); code != 0 {
		return code
	}
	if code := ensureEngine(ctx, fl.Dirs, project); code != 0 {
		return code
	}
	log, _ := projectFile(fl.Dirs, project, "watch.log") //nolint:errcheck // no log file is the watch's default, as on main (#3455: the line only takes the run's Dirs)
	return ui.End(ui.Done(fmt.Sprintf("%s's watch runs in the Engine's worker under %s, logging to %s; %s stops it", project, hostName(), log,
		names.Expand(names.Tool+" {down} --apply"))))
}

// watchBinary is 0 when this binary may be the watch's: it is the
// installed skein (B-652's rule), or this says to run it all the same,
// which is said as an attention line. Otherwise the watch is refused,
// naming the installed skein and the flag (B-668): launchd runs a watch's
// binary at every login and after every crash, so a candidate's watch
// outlives the candidate.
func watchBinary(d paths.Dirs, this bool) int {
	self := resolved(skeinPath())
	installed, from := installedSkein(d)
	switch {
	case self == installed:
		return 0
	case this:
		con.Info("%s", con.Attn(fmt.Sprintf("the watch runs this binary, %s, not the installed skein %s (named by %s): --watch-binary=this; the installed one's up --apply --watch takes it back", self, installed, from)))
		return 0
	}
	return ending.As(ending.Refused, ui.End(ui.Refused(watchRefusal(d))))
}

// watchRefusal is why this binary may not load the watch, "" when it is the
// installed skein: the refusal --apply makes, which a dry run says first.
func watchRefusal(d paths.Dirs) string {
	self := resolved(skeinPath())
	installed, from := installedSkein(d)
	if self == installed {
		return ""
	}
	return fmt.Sprintf("this binary, %s, is not the installed skein %s (named by %s), and %s would run it for the watch at every login: load the watch from %s, or pass --watch-binary=this to run this one",
		self, installed, from, hostName(), installed)
}

// stale is why a loaded job's watch should run again, "" when it need not:
// it does not run, or the binary is newer than the watch it runs, as after
// make install.
func stale(d paths.Dirs, project string, job spec.ServiceJob) string {
	if job.PID == 0 {
		return "loaded, and its watch does not run"
	}
	held, ok := watching(d, project)
	if !ok {
		return ""
	}
	// a release's archive keeps its build time, so its file can be no newer
	// than the watch it replaces: its build says so (B-655)
	if held.Build != "" && held.Build != thisBuild.String() {
		return fmt.Sprintf("the watch runs skein %s, and this is %s", held.Build, thisBuild.String())
	}
	if fi, err := os.Stat(skeinPath()); err == nil && fi.ModTime().After(held.Since) {
		return "the binary is newer than the watch it runs"
	}
	return ""
}

// watching is project's running watch, as its lock says, and false when
// none holds it or it could not be read. It peeks, never taking or writing
// the lock, so a status or a doctor never stands in a watch's way (B-655).
func watching(d paths.Dirs, project string) (plan.Watching, bool) {
	if path, err := projectFile(d, project, "watch.lock"); err == nil {
		held, ok, err := plan.PeekWatch(path)
		return held, ok && err == nil
	}
	return plan.Watching{}, false
}

// DownOptions are down's flags.
type DownOptions struct{ File string }

// Down takes the project off the Engine's list and ends its watch, and
// removes the project's own unit from before the Engine. With no fleet
// left, it boots the Engine out and takes its unit away, so it does not
// come back at login. It stops no agent: stop --all stands them down.
// Where launchd refuses a unit's removal, a watch holding the lock is
// stopped by it instead (byLock, #3606); with none, down refuses.
func Down(d paths.Dirs, o DownOptions) int { //nolint:gocognit // one plan of up to three steps, each said before it is taken
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	if !launchdHere {
		return ui.End(ui.Done("no login service runs a watch here: stop the watch where it runs"))
	}
	project := t.Formation.Project
	ctx := context.Background()
	l := launchd()
	list, err := fleets(d)
	var found engine.Found
	if err == nil {
		found, err = engine.Find(ctx, l, list, project)
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the Engine's list or the host's units: %v", err))
	}
	old, oldJob := oldLabel(project), found.Old
	lock := byLock(d, project, "could not read whether "+old+" is loaded", found.OldErr)
	if found.OldErr != nil && !lock { // what launchd holds is unread (R5)
		return ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v", old, found.OldErr))
	}
	if !found.Handed && !oldJob.Installed && !found.OldThere && !lock {
		return ui.End(ui.Done(project + " is not handed to the Engine, and no unit of its own is loaded"))
	}
	if found.Handed {
		con.Change("take %s off the Engine  its watch ends; the agents run on", project)
	}
	if oldJob.Installed || found.OldThere {
		con.Change("remove %s  %s's own unit from before the Engine, so it does not load at login; the agents run on", old, project)
	}
	if found.Last {
		con.Change("unload %s  no fleet is left for it, so it does not load at login", l.EngineLabel())
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing booted out", applyLine(names.Expand(names.Tool+" {down} --apply"))))
	}
	if found.Handed {
		if _, err := list.Take(ctx, project); err != nil {
			return ui.Die("could not take %s off the Engine: %v", project, err)
		}
		_, lock = watching(d, project) // the worker's watch, ended now rather than at the Engine's next read
	}
	if oldJob.Installed || found.OldThere {
		if removed := l.Remove(ctx, old); removed != nil {
			if lock = byLock(d, project, "could not boot out "+old, removed); !lock {
				return ui.Die("could not boot out %s: %v", old, removed)
			}
			if path, err := l.UnitFile(old); err == nil { // the host kept the file it could not boot out: gone, it does not load at login
				if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return ui.Die("could not remove %s: %v", path, err)
				}
			}
		}
	}
	if found.Last {
		if err := l.Remove(ctx, l.EngineLabel()); err != nil {
			return ui.Die("could not boot out %s: %v", l.EngineLabel(), err)
		}
	}
	return downEnd(d, project, lock)
}

// watchWarnings is doctor's word on the roster at file's watch: its fleet
// not handed to the Engine, or the Engine not loaded or not running, while
// the roster has agents, and the project's own unit from before the Engine.
func watchWarnings(ctx context.Context, d paths.Dirs, file string) []string {
	if !launchdHere || file == "" {
		return nil
	}
	if _, err := os.Stat(file); err != nil {
		return nil
	}
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return nil
	}
	t, err := config.Load(config.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil || len(t.Formation.Agents) == 0 {
		return nil // placeRoster says it does not load
	}
	project, l := t.Formation.Project, launchd()
	log, logErr := projectFile(d, project, "watch.log")
	if logErr != nil {
		log = "the watch's log"
	}
	doc := engine.Doctor{OldLabel: oldLabel(project), Engine: l.EngineLabel(), Project: project, Login: loginItemLine(),
		Up: names.Expand(names.Tool + " {up} --apply --watch"), Why: log + " and " + crashFile + " beside it say why"}
	list, err := fleets(d)
	if err == nil {
		doc.Found, err = engine.Find(ctx, l, list, project)
	}
	if doc.ListErr = err; err == nil && doc.Handed { // the Engine is asked only about a fleet handed to it
		doc.EngineJob, doc.EngineErr = l.State(ctx, doc.Engine)
	}
	if prog, err := l.UnitProgram(doc.EngineJob.Path); err == nil && doc.EngineJob.PID != 0 {
		doc.Program = resolved(prog)
		doc.Installed, doc.From = installedSkein(d)
	}
	return doc.Warnings()
}
