package read

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/viewfake"
)

// What it costs when this fails: the view asks something other than what the
// build wired for its projects, a phase or the run logs.
func TestDefaultReadsTheHostThroughTheWiredPorts(t *testing.T) { //nolint:paralleltest // it wires the process's ports
	host := &viewfake.ViewHost[*formation.Formation, formation.RunLog]{
		Opened: []spec.OpenedProject[*formation.Formation]{{Name: "acme", Status: spec.ProjectMissing}},
		Sight:  spec.PhaseSight{Configured: true, Name: "building"},
	}
	t.Cleanup(spec.RegisterProjectOpener(spec.ProjectOpener[*formation.Formation](host.Projects)))
	t.Cleanup(spec.RegisterPhaseSeer(spec.PhaseSeer[*formation.Formation](host.Phase)))
	t.Cleanup(spec.RegisterRunLogOpener(spec.RunLogOpener[*formation.Formation, formation.RunLog](host.RunLogs)))
	home := isolate.TempDir(t)
	cfg, err := Default(paths.Dirs{Home: home, Config: home, State: home})
	if err != nil {
		t.Fatal(err)
	}
	if ps, err := cfg.Projects(); err != nil || len(ps) != 1 || ps[0].Name != "acme" {
		t.Errorf("projects %+v, %v", ps, err)
	}
	if got := cfg.Phase(t.Context(), &formation.Formation{}); got != host.Sight {
		t.Errorf("phase %+v", got)
	}
	feed, err := cfg.RunLogs(&formation.Formation{}, formation.RunLog{})
	if err != nil || feed(t.Context(), nil) != nil || host.Fed != 1 {
		t.Errorf("run logs: %v, fed %d", err, host.Fed)
	}
}
