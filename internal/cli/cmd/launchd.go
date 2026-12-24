package cmd

// The Engine's host on this machine, and doctor's word on it: whether this
// roster's fleet is one the Engine looks after, and whether the Engine's
// login unit, where one is installed, runs.

import (
	"context"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// loginServiceHere is whether this machine has a login service that skein's
// Engine can run under, whichever it is, as UseService reads it from the Service.
var loginServiceHere bool //nolint:gochecknoglobals // the machine's login service, which a test swaps

// Service is the Engine's host, launchd here, as cmd/skein wires it.
var Service spec.Service

// UseService wires s as the host of the Engine's unit, and whether it drives a login
// service here, and which, from s's own word.
func UseService(s spec.Service) {
	Service = s
	m := s.Manager()
	loginServiceHere, systemdHere, serviceWays = m != spec.ManagerNone, m == spec.ManagerSystemd, s.Ways()
}

var launchd = func() spec.Service { return Service } //nolint:gochecknoglobals // a test swaps the Engine's host

// watchWarnings is doctor's word on the roster at file's watch: its fleet
// not handed to the Engine, or the Engine not loaded or not running, while
// the roster has agents.
func watchWarnings(ctx context.Context, d paths.Dirs, file string) []string {
	if !loginServiceHere || file == "" {
		return nil
	}
	if _, err := os.Stat(file); err != nil {
		return nil
	}
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return nil
	}
	t, err := rostertree.Load(rostertree.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil || len(t.Formation.Agents) == 0 {
		return nil // placeRoster says it does not load
	}
	project, l := t.Formation.Project, launchd()
	doc := engine.Doctor{Engine: l.EngineLabel(), Project: project, Folder: filepath.Dir(file), Login: loginItemLine(),
		Why: engine.LogsSay(d.State, project), Start: names.Tool + " " + names.EngineStart + "", Setup: names.Expand(names.Tool + " {init}")}
	list, err := fleets(d)
	if err == nil {
		doc.Found, err = engine.Find(ctx, list, project)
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
