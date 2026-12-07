// Package engine is the Engine's application half, below the commands: its
// one login unit, what the host and the Engine's list hold for a project,
// a project's own watch unit from before the Engine, and doctor's word on
// them. Its ports, the host's service and the list, are handed in, never
// imported, and it touches no file itself.
package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Unit is the Engine's unit, and the file svc holds it in: skein's engine
// run from the program skein, in the Engine's folder of skein's state
// folder state, logging there, with env.
func Unit(svc spec.Service, state, skein string, env map[string]string) (string, spec.ServiceUnit, error) {
	label := svc.EngineLabel()
	path, err := svc.UnitFile(label)
	if err != nil {
		return "", spec.ServiceUnit{}, err
	}
	if state == "" {
		return "", spec.ServiceUnit{}, errors.New("skein's state folder is not known, where the Engine logs")
	}
	dir := filepath.Join(state, names.Engine)
	return path, spec.ServiceUnit{Label: label, Skein: skein, Dir: dir, Log: filepath.Join(dir, "engine.log"), Env: env,
		Args: []string{names.Engine, names.Serve}}, nil
}

// Found is what the host and the Engine's list hold for one project.
type Found struct {
	// Handed is whether the project is on the list, and Last whether it is
	// the only fleet there.
	Handed, Last bool
	// Old is the project's own unit from before the Engine as the host
	// holds it, and OldThere whether its file is in the host's folder,
	// loaded or not. OldErr is the host's, when it could not say.
	Old      spec.ServiceJob
	OldThere bool
	OldErr   error
}

// Find is what svc and list hold for project. Its error is the list's or
// the host folder's, read before anything else; the host's word on the
// old unit is Found's OldErr, which a caller may stand in for.
func Find(ctx context.Context, svc spec.Service, list spec.FleetList, project string) (Found, error) {
	var f Found
	if list != nil {
		listed, err := list.Read()
		if err != nil {
			return f, err
		}
		f.Handed = slices.ContainsFunc(listed, func(g spec.Fleet) bool { return g.Name == project })
		f.Last = f.Handed && len(listed) == 1
	}
	units, err := svc.Units()
	if err != nil {
		return f, err
	}
	f.OldThere = slices.Contains(units, svc.Label(project))
	f.Old, f.OldErr = svc.State(ctx, svc.Label(project))
	return f, nil
}

// OldProjects are the projects whose own watch unit from before the
// Engine has a file in svc's folder, by name: each label svc gives some
// project, but the Engine's and those in theirs.
func OldProjects(svc spec.Service, theirs ...string) ([]string, error) {
	const mark = "\x00" // a project's name, which no label holds, to cut the label's words around it
	before, after, _ := strings.Cut(svc.Label(mark), mark)
	labels, err := svc.Units()
	if err != nil {
		return nil, err
	}
	theirs = append(theirs, svc.EngineLabel())
	var out []string
	for _, l := range labels {
		rest, ok := strings.CutPrefix(l, before)
		project, ok2 := strings.CutSuffix(rest, after)
		if ok && ok2 && project != "" && !slices.Contains(theirs, l) {
			out = append(out, project)
		}
	}
	return out, nil
}
