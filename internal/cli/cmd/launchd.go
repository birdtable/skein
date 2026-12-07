package cmd

// The watch under launchd (#138): up --apply --watch writes its project's
// launchd agent into ~/Library/LaunchAgents and loads it, so the watch runs
// under launchd, comes back at every login and after a crash, and a reboot
// needs no hand step. One agent per project, so one crash stops only its
// own. down boots it out; doctor says when it is not loaded or not running.

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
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

// watchLabel is project's watch unit as the host names it: dev.skein.<project>
// under launchd.
func watchLabel(project string) string { return launchd().Label(project) }

// watchHere is whether up --apply --watch runs project's watch in this
// process: with --foreground, as launchd's own, or where launchd runs none.
// Otherwise it loads the launchd agent and returns.
func watchHere(foreground bool, project string) bool {
	return foreground || !launchdHere || underService(project)
}

// watchAgent is project's unit file and unit: the watch in the
// foreground, with the environment this up runs with (launchdEnv), in the
// roster's folder by its full path, never "." (#206).
func watchAgent(d paths.Dirs, f *formation.Formation) (string, spec.ServiceUnit, error) {
	label := watchLabel(f.Project)
	path, err := launchd().UnitFile(label)
	if err != nil {
		return "", spec.ServiceUnit{}, err
	}
	log, err := projectFile(d, f.Project, "watch.log")
	crash, cerr := projectFile(d, f.Project, crashFile)
	if err = cmp.Or(err, cerr); err != nil {
		return "", spec.ServiceUnit{}, err
	}
	file := rosterPath(f)
	env := launchdEnv(d)
	if systemdHere {
		env[watchUnitVar] = label
	}
	return path, spec.ServiceUnit{Label: label, Skein: skeinPath(), Dir: filepath.Dir(file), File: file, Log: crash, WatchLog: log, Env: env}, nil
}

// configHomeLine says which Claude config home a watch with env runs
// with. A login item outlives the shell that wrote it, so a shell on
// another config home is said where its plist is written, never passed on
// unseen (#206).
func configHomeLine(env map[string]string) string {
	if v := env[spec.ConfigDirVar]; v != "" {
		return "the watch runs with " + spec.ConfigDirVar + "=" + v
	}
	return "the watch runs with the default config home"
}

// loadWatch is up --apply --watch from a person or an agent: the project's
// unit installed through the host, and the watch left to it. A unit that
// changed replaces the one the host holds; the label taken from another
// file, as a plist made by hand, is removed first, so one project never has
// two watches; an unchanged one is left, and run again when the binary is
// newer than the watch it runs or it does not run.
func loadWatch(ctx context.Context, fl *crew, this bool) int {
	if code := watchBinary(fl.Dirs, this); code != 0 {
		return code
	}
	label := watchLabel(fl.Roster.Project)
	path, unit, err := watchAgent(fl.Dirs, fl.Roster)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not tell where %s's watch unit goes: %v", fl.Roster.Project, err))
	}
	l := launchd()
	job, err := l.State(ctx, label)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v%s", label, err, noSession()))
	}
	if job.Installed && job.Path != path {
		con.Change("unload %s  loaded from %s: one watch per project", label, ui.Name(job.Path))
		if err := l.Remove(ctx, label); err != nil {
			return ui.Die("could not boot out %s: %v", label, err)
		}
		job = spec.ServiceJob{}
	}
	changed := false
	if have, err := os.ReadFile(path); err != nil || !bytes.Equal(have, l.Unit(unit)) { //nolint:gosec // the person's own LaunchAgents
		changed = true
		con.Change("write %s  runs skein up --apply --watch at login, and again if it dies", ui.Name(path))
		con.Info("%s", con.Note(configHomeLine(launchdEnv(fl.Dirs))))
		if job.Installed {
			con.Change("unload %s  its %s changed", label, unitWord())
		}
	}
	switch why := stale(fl.Dirs, fl.Roster.Project, job); {
	case !job.Installed || changed:
		con.Change("load %s  at login, and now", label)
		con.Info("%s", con.Note(loginItemLine(fl.Roster.Project)))
		if err := l.Install(ctx, unit); err != nil {
			return ui.Die("could not load %s: %v", label, err)
		}
	case why != "":
		con.Change("kickstart %s  %s", label, why)
		if err := l.Restart(ctx, label); err != nil {
			return ui.Die("could not run %s again: %v", label, err)
		}
	default:
		con.Info("%s", con.Note(label+" is loaded and its watch runs, unchanged"))
	}
	log, _ := projectFile(fl.Dirs, fl.Roster.Project, "watch.log") //nolint:errcheck // no log file is the watch's default, as on main (#3455: the line only takes the run's Dirs)
	return ui.End(ui.Done(fmt.Sprintf("%s's watch runs under %s, logging to %s; %s stops it", fl.Roster.Project, hostName(), log,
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

// Down boots the project's launchd agent out and takes its plist away, so
// its watch stops and does not come back at login. It stops no agent:
// stop --all stands them down. Where launchd refuses, a watch holding the
// lock is stopped by it instead (byLock, #3606); with none, down refuses.
func Down(d paths.Dirs, o DownOptions) int { //nolint:gocognit // as on main; the signature only takes the run's Dirs (#3455)
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	if !launchdHere {
		return ui.End(ui.Done("no login service runs a watch here: stop the watch where it runs"))
	}
	label := watchLabel(t.Formation.Project)
	ctx := context.Background()
	l := launchd()
	job, err := l.State(ctx, label)
	loaded := job.Installed
	lock := byLock(d, t.Formation.Project, "could not read whether "+label+" is loaded", err)
	if err != nil && !lock { // what launchd holds is unread (R5)
		return ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v", label, err))
	}
	path, _, err := watchAgent(d, t.Formation)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not tell where %s's watch unit goes: %v", t.Formation.Project, err))
	}
	_, statErr := os.Stat(path)
	if !loaded && !lock && statErr != nil {
		return ui.End(ui.Done(label + " is not loaded"))
	}
	if loaded {
		con.Change("unload %s  its watch stops; the agents run on", label)
	}
	if statErr == nil {
		con.Change("remove %s  so it does not load at login", ui.Name(path))
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing booted out", applyLine(names.Expand(names.Tool+" {down} --apply"))))
	}
	if loaded {
		removed := l.Remove(ctx, label)
		if removed != nil {
			if lock = byLock(d, t.Formation.Project, "could not boot out "+label, removed); !lock {
				return ui.Die("could not boot out %s: %v", label, removed)
			}
		}
		if job.Path != "" && job.Path != path {
			con.Info("%s", con.Note("it was loaded from "+job.Path+", which is left"))
		}
		if removed == nil {
			return downEnd(d, t.Formation.Project, lock)
		}
	}
	if statErr == nil {
		if err := os.Remove(path); err != nil {
			return ui.Die("could not remove %s: %v", path, err)
		}
	}
	return downEnd(d, t.Formation.Project, lock)
}

// watchWarnings is doctor's word on the roster at file's watch: none
// loaded, or loaded and not running, while the roster has agents.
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
	label := watchLabel(t.Formation.Project)
	job, err := launchd().State(ctx, label)
	up := names.Expand(names.Tool + " {up} --apply --watch")
	log, logErr := projectFile(d, t.Formation.Project, "watch.log")
	if logErr != nil {
		log = "the watch's log"
	}
	why := log + " and " + crashFile + " beside it say why"
	switch {
	case err != nil:
		return []string{fmt.Sprintf("whether %s's watch is loaded could not be read: %v", t.Formation.Project, err)}
	case !job.Installed:
		return []string{fmt.Sprintf("%s is not installed: %s has agents and no watch, so nothing wakes or restarts them, and a reboot brings none back; %s installs it",
			label, t.Formation.Project, up)}
	case job.Phase == spec.PhaseFailed && job.PID == 0:
		return []string{fmt.Sprintf("%s is failed (%s): %s, and %s runs it again", label, job.Reason, why, up)}
	case job.PID == 0:
		return []string{fmt.Sprintf("%s is %s: its watch does not run; %s, and %s runs it again", label, job.Phase, why, up)}
	}
	out := []string{label + " is running; " + loginItemLine(t.Formation.Project)}
	if prog, err := launchd().UnitProgram(job.Path); err == nil {
		if installed, from := installedSkein(d); resolved(prog) != installed {
			out = append(out, fmt.Sprintf("%s runs %s, not the installed skein %s (named by %s): %s from %s takes it back",
				label, prog, installed, from, names.Expand(names.Tool+" {up} --apply --watch"), installed))
		}
	}
	return out
}
