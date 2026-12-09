package cmd

// view, where Skein Web, the live view the Engine serves on loopback,
// answers; and Skein Web itself, which engine web serves.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/jobs"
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

// View says where Skein Web answers, opened on the project the command
// means, in this order: --project, --file, SKEIN_PROJECT, the folder walked
// up, and otherwise every project. The Engine serves Skein Web on
// view_addr while it runs (engine web); view serves nothing itself and
// starts nothing (R1). Nothing answering there is refused, naming the
// Engine's start. A view launchd starts on its socket, from the unit setup
// installed before the Engine served the page, serves as it did, until
// setup takes that unit away.
func View(ctx context.Context, d paths.Dirs, o ViewOptions) int {
	at, code := viewScope(d, o) //nolint:contextcheck // view.ListenAddr bounds its own lookup of localhost, at 2 s
	if code != 0 {
		return code
	}
	// launchd started this view on its socket, so nothing else holds it
	ls, err := view.Activated()
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not take launchd's socket for the view: %v", err))
	}
	if ls != nil {
		return serveWeb(ctx, d, o.Version, at, ls)
	}
	switch _, err := o.Probe.Ask(at.listen); {
	case err == nil:
		con.Log("Skein Web answers on %s", con.Action(at.where))
		return ui.End(ui.Done("served by the Engine"))
	case !view.Refused(err):
		return ending.As(ending.Usage, ui.End(ui.Refused(fmt.Sprintf("something else holds %s (%v). Name another in machine.toml's view_addr", at.addr, err))))
	}
	return ending.As(ending.NotReady, ui.End(ui.Refused(fmt.Sprintf("nothing answers on %s. The Engine serves Skein Web there while it runs: %s starts it, and %s says why the page is not served",
		at.addr, ui.Name("skein engine start"), ui.Name(filepath.Join(d.State, "web.log"))))))
}

// viewAt is where a view of scope is: the address as given, the one to
// listen on and the page's URL.
type viewAt struct {
	addr, listen, where string
	scope               registry.Scope
}

// viewScope is where o's view is, or the code of its refusal, said.
func viewScope(d paths.Dirs, o ViewOptions) (viewAt, int) {
	if o.Addr == "" {
		o.Addr = viewAddr(d)
	}
	listen, err := view.ListenAddr(o.Addr)
	if err != nil {
		return viewAt{}, ending.As(ending.Usage, ui.End(ui.Refused(err.Error())))
	}
	cwd, _ := os.Getwd()                                                                                                                           //nolint:errcheck // no folder: the walk finds nothing
	scope, err := registry.Resolve(registry.Ask{Project: o.Project, File: o.File, All: o.All, Env: os.Getenv("SKEIN_PROJECT"), Cwd: cwd, Dirs: d}) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment, as on main (#3455: the line only takes the run's Dirs)
	switch {
	case errors.Is(err, registry.ErrUnknownProject):
		return viewAt{}, ending.As(ending.Usage, ui.End(ui.Refused(err.Error()+". skein view --all lists the projects that are")))
	case err != nil && scope.File != "":
		return viewAt{}, ending.As(ending.NotReady, ui.Die("%s", err.Error()))
	case err != nil:
		return viewAt{}, ending.As(ending.Failed, ui.Die("could not read the project registry: %v", err))
	}
	where := "http://" + o.Addr + "/"
	if scope.Name != "" {
		where += "p/" + scope.Name + "/"
	}
	if o.Agent != "" {
		if code := checkAgent(d, scope, o.Agent); code != 0 {
			return viewAt{}, code
		}
		where += "agents/" + url.PathEscape(o.Agent)
	}
	return viewAt{addr: o.Addr, listen: listen, where: where, scope: scope}, 0
}

// serveWeb serves Skein Web at at until ctx ends or an interrupt comes, on
// ls where launchd handed one, else listening on at.listen.
func serveWeb(ctx context.Context, d paths.Dirs, version string, at viewAt, ls view.Handed) int {
	cfg, err := view.ReaderConfig(d) //nolint:contextcheck // the reader's store outlives every answer, so it makes its own context
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not find the folders the view reads: %v", err))
	}
	cfg.Observe, cfg.Projects, cfg.LastHooks, cfg.Notices, cfg.Stalled = observe.Port{}, func() ([]registry.Project, error) { return at.scope.Served(d) }, statusread.LastHooks{State: d.State, Reads: EngineReads}.For, statusread.Notices{State: d.State, Reads: EngineReads}.Failing(Engine.List), jobs.StalledNow(d) //nolint:contextcheck // the registry bounds its own wait on the Engine
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	con.Log("serving the view on %s", con.Action(at.where))
	con.Info("%s", con.Note("loopback only. For a phone on the tailnet: tailscale serve --bg http://"+at.addr))
	// machine.toml's [view] hosts, names beyond loopback's and *.ts.net;
	// a machine.toml that does not read was said by the reader.
	mc, _ := machine.ReadConfig(cfg.MachineFile) //nolint:errcheck // no file is no extra names
	guard := view.Guard{Hosts: mc.View.Hosts, Log: logx.New(os.Stderr)}
	rd := read.New(cfg)
	defer rd.Close()
	h := view.Server(view.Options{Reader: rd, Version: version, Pages: web.Handler(web.Carried()), Done: ctx.Done(), Guard: guard})
	if err := view.Serve(ctx, at.listen, ls, h); err != nil {
		return ui.Die("the view stopped: %v", err)
	}
	return ui.End(ui.Done("stopped serving the view"))
}

// viewAddr is the address with no --addr: machine.toml's view_addr, then
// the default. A machine.toml that does not read is said,
// and the default taken (R9).
func viewAddr(d paths.Dirs) string {
	addr, err := machine.ViewAddr(d)
	if err != nil {
		con.Info("%s", con.Note(fmt.Sprintf("machine.toml could not be read (%v), so the view takes %s", err, view.DefaultAddr)))
	}
	return cmp.Or(addr, view.DefaultAddr)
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
