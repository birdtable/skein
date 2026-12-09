package cmd

// The watch under the Engine: up --apply --watch hands its fleet to the
// Engine and writes the Engine's one launchd agent into
// ~/Library/LaunchAgents and loads it, so every fleet's watch runs in a
// worker of one process per user, which comes back at every login and after
// a crash, and a reboot needs no hand step. Each worker is a process of its
// own, so one fleet's crash stops only its own. down takes the fleet back,
// and the Engine with the last one; doctor says when it is not loaded or
// not running.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// launchdHere is whether this machine runs a watch under a login service:
// launchd on macOS, systemd's user manager on Linux (watchhost.go), as
// UseService reads it from the Service.
var launchdHere bool //nolint:gochecknoglobals // the machine's login service, which a test swaps

// Service is the Engine's host, launchd here, as cmd/skein wires it (#781).
var Service spec.Service

// UseService wires s as the host of the Engine's unit, and whether it drives a login
// service here, and which, from s's own word.
func UseService(s spec.Service) {
	Service = s
	m := s.Manager()
	launchdHere, systemdHere = m != spec.ManagerNone, m == spec.ManagerSystemd
}

// WatchLog takes the streams into a day log until restore: adapters/daylog (#3527).
var WatchLog func(path string) (restore func()) //nolint:gochecknoglobals // the binary's wiring, as Service
var launchd = func() spec.Service { return Service }

// crashFile, beside watch.log, holds the unit's own stdout and stderr (#3527).
const crashFile = "watch.crash.log"

// loadWatch is up --apply --watch from a person or an agent (watchReady
// refuses it first): the Engine's one unit installed and running, and only
// then the fleet handed to it, so a host that can't run the unit, as
// systemd with no user session, is refused with nothing handed over. A unit that changed replaces the one the host holds; the
// label taken from another file, as a plist made by hand, is removed
// first; an unchanged one is left, and run again when the binary is newer
// than the watch it runs or it does not run.
func loadWatch(ctx context.Context, fl *crew, this bool) int {
	if code := watchReady(fl.Dirs, this); code != 0 {
		return code
	}
	if !launchdHere {
		return handHere(ctx, fl)
	}
	project := fl.Roster.Project
	list, err := fleets(fl.Dirs)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not hand %s to the Engine: %v", project, err))
	}
	if code := ensureEngine(ctx, fl.Dirs, project); code != 0 {
		return code
	}
	env := launchdEnv(fl.Dirs)
	if code := handOver(ctx, list, spec.Fleet{Name: project, File: rosterPath(fl.Roster), Env: env}); code != 0 {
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

// DownOptions are down's flags.
type DownOptions struct{ File string }

// Down takes the project off the Engine's list, whose worker ends at the
// Engine's next reading of it. It never stops the Engine or touches its unit, with a
// fleet left or none. It stops no agent: stop --all stands them down.
func Down(d paths.Dirs, o DownOptions) int {
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	if !launchdHere {
		return downHere(d, t.Formation.Project)
	}
	project := t.Formation.Project
	ctx := context.Background()
	list, err := fleets(d)
	var found engine.Found
	if err == nil {
		found, err = engine.Find(list, project)
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the Engine's list: %v", err))
	}
	if !found.Handed {
		return ui.End(ui.Done(project + " is not handed to the Engine"))
	}
	con.Change("take %s off the Engine  its watch ends; the agents run on", project)
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing taken off", applyLine(names.Expand(names.Tool+" {down} --apply"))))
	}
	if _, err := list.Take(ctx, project); err != nil {
		return ui.Die("could not take %s off the Engine: %v", project, err)
	}
	return ui.End(ui.Done(project + "'s watch is down; " + names.Expand(names.Tool+" {up} --apply --watch") + " brings it back"))
}

// watchWarnings is doctor's word on the roster at file's watch: its fleet
// not handed to the Engine, or the Engine not loaded or not running, while
// the roster has agents.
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
	log := "the Engine's log"
	if d.State != "" {
		log = filepath.Join(d.State, names.Engine, spec.EngineLogFile)
	}
	crash, crashErr := projectFile(d, project, crashFile)
	if crashErr != nil {
		crash = "the fleet's " + crashFile
	}
	doc := engine.Doctor{Engine: l.EngineLabel(), Project: project, Login: loginItemLine(),
		Up: names.Expand(names.Tool + " {up} --apply --watch"), Why: log + " and " + crash + " say why", Setup: names.Expand(names.Tool + " {setup} --apply")}
	list, err := fleets(d)
	if err == nil {
		doc.Found, err = engine.Find(list, project)
	}
	if doc.ListErr = err; err == nil && doc.Handed { // the Engine is asked only about a fleet handed to it
		doc.EngineJob, doc.EngineErr = l.State(ctx, doc.Engine)
	}
	if prog, err := l.UnitProgram(doc.EngineJob.Path); err == nil && doc.EngineJob.Installed {
		doc.Program = resolved(prog)
		doc.Installed, doc.Skein, doc.From = installedEngine(d)
	}
	return doc.Warnings()
}
