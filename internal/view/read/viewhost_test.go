package read

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/viewfake"
)

// What it costs when this fails: the view asks something other than what the
// build wired for its projects, a phase, the account switcher, a binding or
// this machine.
func TestDefaultReadsTheHostThroughTheWiredPorts(t *testing.T) { //nolint:paralleltest // it wires the process's ports
	host := &viewfake.ViewHost[*formation.Formation]{
		Opened: []spec.OpenedProject[*formation.Formation]{{Name: "acme", Status: spec.ProjectMissing}},
		Sight:  spec.PhaseSight{Configured: true, Name: "building"},
	}
	t.Cleanup(spec.RegisterProjectOpener(spec.ProjectOpener[*formation.Formation](host.Projects)))
	t.Cleanup(spec.RegisterPhaseSeer(spec.PhaseSeer[*formation.Formation](host.Phase)))
	t.Cleanup(spec.RegisterViewAccounts(viewfake.ViewAccounts("switcher", []spec.ConfigHome{{Label: "work"}}, spec.SwitcherRow{Label: "work"})))
	t.Cleanup(spec.RegisterBindingRead(viewfake.Bindings(spec.Binding{Project: "acme", Agent: "hub", Home: "work"})))
	prev := Wired
	Wired = Host{Machine: func(string) spec.MachineInfo { return spec.MachineInfo{} },
		Procs: func() (spec.ProcTable, error) { return nil, nil }, Alive: func(int, string) spec.Tri { return spec.Unread },
		Footprint: func(int) (int64, error) { return 0, nil }, ProcStart: func(string) (time.Time, bool) { return time.Time{}, false },
		Git: func(context.Context, string) (spec.Worktree, error) { return spec.Worktree{}, nil }, Branches: noBranches{}}
	t.Cleanup(func() { Wired = prev })
	home := isolate.TempDir(t)
	cfg, err := Default(paths.Dirs{Home: home, Config: home, State: home}, MachineFiles{Path: func(d paths.Dirs) (string, error) { return d.Config + "/machine.toml", nil },
		Read: func(string) (spec.MachineFileView, error) { return spec.MachineFileView{}, spec.ErrNoMachineFile }})
	if err != nil {
		t.Fatal(err)
	}
	if ps, err := cfg.Projects(); err != nil || len(ps) != 1 || ps[0].Name != "acme" {
		t.Errorf("projects %+v, %v", ps, err)
	}
	if got := cfg.Phase(t.Context(), &formation.Formation{}); got != host.Sight {
		t.Errorf("phase %+v", got)
	}
	if a, err := cfg.ReadAccounts(cfg.CswapDir); cfg.CswapDir != "switcher" || err != nil || len(a.Rows) != 1 {
		t.Errorf("accounts in %q: %+v, %v", cfg.CswapDir, a.Rows, err)
	}
	if h := cfg.FindHomes(); len(h) != 1 || h[0].Label != "work" {
		t.Errorf("homes %+v", h)
	}
	if b, err := cfg.Binding(t.Context(), cfg.Dirs, "acme", "hub"); err != nil || b.Home != "work" {
		t.Errorf("binding %+v, %v", b, err)
	}
	if cfg.MachineFile != home+"/machine.toml" {
		t.Errorf("machine.toml %q, want the Host's", cfg.MachineFile)
	}
}

// noBranches is a git that reads nothing.
type noBranches struct{ spec.Git }
