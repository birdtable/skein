package cmd

// view, the live view on loopback, of every project on the machine.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/signal"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/logx"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/view/web"
	"github.com/birdtable/skein/internal/view"
	"github.com/birdtable/skein/internal/view/read"
)

// ViewOptions are view's flags.
type ViewOptions struct {
	// File is --file, "" when it was not given.
	File    string
	Project string
	// Agent opens the project's page on that agent.
	Agent string
	All   bool
	// Addr is --addr, "" when it was not given: machine.toml's view_addr,
	// then the default.
	Addr    string
	Version string
	Probe   view.Prober // whether a view answers already: a fake in a test, nil for view.Probe
}

// View serves every project on the machine, and opens on the one the
// command means, in this order: --project, --file, SKEIN_PROJECT, the folder
// walked up, and otherwise every project. A view already answering on the
// address is used, and nothing is started.
func View(ctx context.Context, d paths.Dirs, o ViewOptions) int {
	if o.Addr == "" {
		o.Addr = viewAddr(d)
	}
	listen, err := view.ListenAddr(o.Addr)
	if err != nil {
		return ending.As(ending.Usage, ui.End(ui.Refused(err.Error())))
	}
	cwd, _ := os.Getwd()                                                                                                                           //nolint:errcheck // no folder: the walk finds nothing
	scope, err := registry.Resolve(registry.Ask{Project: o.Project, File: o.File, All: o.All, Env: os.Getenv("SKEIN_PROJECT"), Cwd: cwd, Dirs: d}) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment, as on main (#3455: the line only takes the run's Dirs)
	switch {
	case errors.Is(err, registry.ErrUnknownProject):
		return ending.As(ending.Usage, ui.End(ui.Refused(err.Error()+". skein view --all lists the projects that are")))
	case err != nil && scope.File != "":
		return ending.As(ending.NotReady, ui.Die("%s", err.Error()))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("could not read the project registry: %v", err))
	}
	where := "http://" + o.Addr + "/"
	if scope.Name != "" {
		where += "p/" + scope.Name + "/"
	}
	if o.Agent != "" {
		if code := checkAgent(d, scope, o.Agent); code != 0 {
			return code
		}
		where += "agents/" + url.PathEscape(o.Agent)
	}
	// launchd started this view on its socket, so nothing else holds it
	ls, err := view.Activated()
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not take launchd's socket for the view: %v", err))
	}
	if ls == nil {
		switch _, err := o.Probe.Ask(listen); {
		case err == nil:
			con.Log("a skein view already answers on %s", con.Action(where))
			return ui.End(ui.Done("started nothing"))
		case !view.Refused(err):
			return ending.As(ending.Usage, ui.End(ui.Refused(fmt.Sprintf("something else holds %s (%v). Name another with --addr", o.Addr, err))))
		}
	}
	cfg, err := read.Default(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not find the folders the view reads: %v", err))
	}
	cfg.Projects, cfg.LastHooks = func() ([]registry.Project, error) { return served(d, scope) }, statusread.LastHooks{State: d.State, List: Engine.List, Reads: EngineReads}.For
	if cfg.IndexErr != nil {
		ui.Warn("%s", con.Note("the index did not open, so transcripts are read whole (R9): "+cfg.IndexErr.Error()))
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	con.Log("serving the view on %s", con.Action(where))
	con.Info("%s", con.Note("loopback only. For a phone on the tailnet: tailscale serve --bg http://"+o.Addr))
	// machine.toml's [view] hosts, names beyond loopback's and *.ts.net;
	// a machine.toml that does not read was said by the reader.
	mc, _ := machine.ReadConfig(cfg.MachineFile) //nolint:errcheck // no file is no extra names
	guard := view.Guard{Hosts: mc.View.Hosts, Log: logx.New(os.Stderr)}
	rd := read.New(cfg)
	defer rd.Close()
	h := view.Server(view.Options{Reader: rd, Version: o.Version, Pages: web.Handler(web.Carried()), Done: ctx.Done(), Guard: guard})
	if err := view.Serve(ctx, listen, ls, h); err != nil {
		return ui.Die("the view stopped: %v", err)
	}
	return ui.End(ui.Done("stopped serving the view"))
}

// viewAddr is the address with no --addr: machine.toml's view_addr, then
// the default. A machine.toml that does not read is said,
// and the default taken (R9).
func viewAddr(d paths.Dirs) string {
	p, err := machine.ConfigPath(d)
	if err != nil {
		return view.DefaultAddr
	}
	c, err := machine.ReadConfig(p)
	switch {
	case errors.Is(err, machine.ErrNoConfig):
	case err != nil:
		con.Info("%s", con.Note(fmt.Sprintf("machine.toml could not be read (%v), so the view takes %s", err, view.DefaultAddr)))
	case c.ViewAddr != "":
		return c.ViewAddr
	}
	return view.DefaultAddr
}

// served is every registered project, read again on each request so one
// registered after the view started appears, and the project the
// command found when the registry does not hold it. A state folder with no
// entry is not served: a leftover from a trial is no project.
func served(d paths.Dirs, scope registry.Scope) ([]registry.Project, error) {
	ps, err := registry.Registered(d)
	if err != nil {
		return nil, err
	}
	if scope.File == "" || scope.Name == "" {
		return ps, nil
	}
	for i, p := range ps {
		if p.Name == scope.Name && p.File == scope.File {
			return ps, nil
		} else if p.Name == scope.Name {
			ps = append(ps[:i], ps[i+1:]...)
			break
		}
	}
	f, err := formation.Load(d, scope.File)
	p := registry.Project{Name: scope.Name, File: scope.File, Status: registry.Unregistered, Formation: f,
		Err: fmt.Errorf("%s is not in the registry; a command that changes things registers it", scope.File)}
	if err != nil {
		p.Status, p.Formation, p.Err = registry.Unreadable, nil, err
	}
	return append(ps, p), nil
}

// checkAgent is 0 for an agent scope's roster declares, else 64, said.
func checkAgent(d paths.Dirs, scope registry.Scope, agent string) int {
	if scope.Name == "" || scope.File == "" {
		return ending.As(ending.Usage, ui.End(ui.Refused("--agent needs its project: --project, --file, or a folder with a skein.toml")))
	}
	f, err := formation.Load(d, scope.File)
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%s", err.Error()))
	}
	names := make([]string, 0, len(f.Agents))
	for _, a := range f.Agents {
		if a.Name == agent {
			return 0
		}
		names = append(names, a.Name)
	}
	msg := fmt.Sprintf("%s declares no agent called %s", f.Project, agent)
	if s := config.Nearest(agent, names); s != "" {
		msg += ". Did you mean " + s + "?"
	}
	return ending.As(ending.Usage, ui.End(ui.Refused(msg)))
}
