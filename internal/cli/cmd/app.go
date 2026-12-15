package cmd

// The app bare skein opens at a terminal: the frame over the fleets skein
// knows, read through Skein Web's own reader, which prints nothing, so no
// line lands on the full screen.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/view"
	"github.com/birdtable/skein/internal/view/read"
)

// engineAsk is how long the app waits for the Engine to say it is up.
const engineAsk = 1500 * time.Millisecond

// App runs skein's terminal app full screen until q, opened on the Fleets
// screen with roster's fleet, the one this folder resolves to, selected.
// Off a terminal it refuses as a usage error.
func App(roster string) int {
	d, unread := FoldersOrUnread()
	src := appSource{d: d, unread: unread, here: samePath(roster)}
	defer src.close()
	return runApp(tui.New(appLook()).Reading(context.Background(), src.read).Making(fleetMaker{})) //nolint:forbidigo // the command has no context of its own, as up's
}

// CanAsk is whether a person can be asked here: a terminal on both streams,
// and not an agent's session, which runs skein through its own tools with
// nobody at the keys. Every question skein asks, and the app, waits on it.
func CanAsk() bool { return con.CanAsk() && os.Getenv("SKEIN_AGENT") == "" } //nolint:forbidigo // SKEIN_AGENT, read here as before the move to go-console, which moved only the session

// TUI is App with no fleet of this folder's.
func TUI() int { return App("") }

// appLook is skein's look for the terminal, the mark's colours the banner's.
func appLook() widgets.Look {
	l := widgets.LookFor(os.Getenv, ui.Theme(), true) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment, and the look reads NO_COLOR alone
	l.Mark = ui.Wordmark()
	return l
}

// runApp runs m, an ending for each way it stops.
func runApp(m *tui.Model) int {
	err := tui.Run(opening(m))
	switch {
	case errors.Is(err, tui.ErrNoTerminal):
		return ending.As(ending.Usage, ui.End(ui.Refused(err.Error())))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the terminal app stopped: %v", err))
	}
	return 0
}

// appSource reads the app's world: the registry and the Engine at once, and
// each fleet's counts through the view's reader, made on the first ask for
// them and kept.
type appSource struct {
	d      paths.Dirs
	unread string
	here   func(string) bool
	once   sync.Once
	rd     *read.Reader
	rdErr  error
}

func (s *appSource) read(ctx context.Context, counts bool) tui.World {
	w := tui.World{Version: thisBuild.Version, Engine: s.engine(ctx), Counted: counts}
	if w.Engine == tui.EngineOther {
		w.EngineWhy = reasons.RestartEngine()
	}
	if s.unread != "" {
		w.Unread = s.unread
		return w
	}
	projects, err := s.projects() //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		w.Unread = err.Error()
		return w
	}
	for _, p := range projects {
		f := tui.Fleet{Name: p.Name, Here: s.here(p.File)}
		if p.Formation != nil {
			f.Agents = len(p.Formation.AgentNames())
		}
		if p.Err != nil {
			f.Why = p.Err.Error()
		}
		w.Fleets = append(w.Fleets, f)
	}
	if counts {
		s.count(ctx, &w)
	}
	return w
}

// count fills each fleet's counts from the view's home, or says why not.
func (s *appSource) count(ctx context.Context, w *tui.World) {
	s.once.Do(func() {
		cfg, err := view.ReaderConfig(s.d)
		if err != nil {
			s.rdErr = err
			return
		}
		cfg.Observe, cfg.Projects = observe.Port{}, s.projects
		s.rd = read.New(cfg)
	})
	if s.rdErr != nil {
		for i := range w.Fleets {
			w.Fleets[i].Why = s.rdErr.Error()
		}
		return
	}
	h, err := s.rd.Home(ctx)
	if err != nil {
		for i := range w.Fleets {
			w.Fleets[i].Why = err.Error()
		}
		return
	}
	for _, p := range h.Projects {
		for i := range w.Fleets {
			if w.Fleets[i].Name == p.Name {
				f := &w.Fleets[i]
				f.Agents, f.Running, f.NeedsYou, f.Read = p.Total, p.Running, p.NeedsYou, true
			}
		}
	}
}

// projects is every fleet skein knows, as the registry opens them.
func (s *appSource) projects() ([]registry.Project, error) { return registry.Projects(s.d) }

func (s *appSource) close() {
	if s.rd != nil {
		s.rd.Close()
	}
}

// engine is the Engine as the brand line tells it.
func (s *appSource) engine(ctx context.Context) tui.Engine {
	if EngineDoor == nil || s.d.State == "" {
		return tui.EngineUnread
	}
	ctx, cancel := context.WithTimeout(ctx, engineAsk)
	defer cancel()
	switch err := EngineDoor(s.d.State).Up(ctx); {
	case err == nil:
		return tui.EngineUp
	case errors.Is(err, spec.ErrEngineNeverRan):
		return tui.EngineNeverRan
	case errors.Is(err, spec.ErrEngineDown):
		return tui.EngineDown
	case errors.Is(err, spec.ErrDoorMismatch):
		return tui.EngineOther
	}
	return tui.EngineUnread
}

// samePath is whether a roster file is roster, with links followed: "" is
// none's.
func samePath(roster string) func(string) bool {
	want := realPath(roster)
	return func(file string) bool { return want != "" && realPath(file) == want }
}

func realPath(p string) string {
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// fleetMaker is the app's new fleet: skein init's own plan and its one writer.
type fleetMaker struct{}

func (fleetMaker) Dir() string {
	d, err := initDir(InitOptions{})
	if err != nil {
		return "."
	}
	return d
}

func (fleetMaker) Teams() []string {
	var out []string
	for _, c := range teamChoices() {
		out = append(out, c.Blurb)
	}
	return out
}

func (fleetMaker) plan(dir string, team int) (InitPlan, error) {
	return PlanInit(InitOptions{Dir: dir, Team: team})
}

func (f fleetMaker) Plan(dir string, team int) ([]string, error) {
	p, err := f.plan(dir, team)
	if err != nil {
		return nil, err
	}
	return []string{"write " + p.Toml + "  " + p.What, "write " + filepath.Join(p.Dir, p.Runlog)}, nil
}

func (f fleetMaker) Apply(_ context.Context, dir string, team int) error {
	p, err := f.plan(dir, team)
	if err != nil {
		return err
	}
	return p.Apply()
}
