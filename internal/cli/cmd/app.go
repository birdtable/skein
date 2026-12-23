package cmd

// The app bare skein opens at a terminal: the frame over the fleets skein
// knows, read through Skein Web's own reader, which prints nothing, so no
// line lands on the full screen.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/view/read"
)

// engineAsk is how long the app waits for the Engine to say it is up.
const engineAsk = 1500 * time.Millisecond

// App runs skein's terminal app full screen until q, opened on the Fleets
// screen with roster's fleet, the one this folder resolves to, selected.
// commands is what Every command lists.
// Off a terminal it refuses as a usage error.
func App(roster string, commands []tui.Command) int {
	d, unread := FoldersOrUnread()
	src := appSource{d: d, unread: unread, here: samePath(roster)}
	defer src.close()
	ctx := context.Background() //nolint:forbidigo // the command has no context of its own, as up's
	// nothing is read here: the frame is drawn first, whatever a read takes,
	// and turns to this folder's fleet once the fleets are read
	return ShowApp(tui.New(appLook()).Naming(thisBuild.Version).OpenHere().Reading(ctx, src.read).Listing(commands).Warning(src.warnings).ReadingMac(src.mac).Picking(src.roster).Opening(appAgents{&src}).Looking(src.looks(agentEnv())).Planning(planner(runSelf, startsAtLogin)).Logging(src.runLog).Saving(src.work).
		Making(makerFor(d, runSelf)).Acting(handFor(&src, agentEnv(), runSelf)))
}

// CanAsk is whether a person can be asked here: a terminal on both streams,
// and not an agent's session, which runs skein through its own tools with
// nobody at the keys, nor a run told to ask nothing (--no-input). Every
// question skein asks, and the app, waits on it.
func CanAsk() bool { return con.CanAsk() && !ui.Run.NoInput && os.Getenv("SKEIN_AGENT") == "" } //nolint:forbidigo // SKEIN_AGENT, read here as before the move to go-console, which moved only the session

// noColour is the environment the app's look reads, NO_COLOR alone, which
// --no-color sets for the one run.
func noColour(name string) string {
	if ui.Run.NoColour {
		return "1"
	}
	return os.Getenv(name) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment, and the look reads NO_COLOR alone
}

// appLook is skein's look for the terminal, the mark's colours the banner's.
func appLook() widgets.Look {
	l := widgets.LookFor(noColour, ui.Theme(), true)
	l.Mark = ui.Wordmark()
	return l
}

// ShowApp is what App hands its model: the terminal, and in a test a stand-in
// that reads the screen the app opens on.
var ShowApp = runApp //nolint:gochecknoglobals // the one seam on the terminal, set only by a test

// runApp runs m, an ending for each way it stops.
func runApp(m *tui.Model) int {
	err := tui.Run(m)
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
	d        paths.Dirs
	unread   string
	here     func(string) bool
	once     sync.Once
	rd       *read.Reader
	rdErr    error
	claude   string // Claude Code's version, once read
	claudeMu sync.Mutex
}

func (s *appSource) read(ctx context.Context, counts bool) tui.World {
	w := tui.World{Version: thisBuild.Version, Engine: s.engine(ctx), Counted: counts}
	switch w.Engine {
	case tui.EngineOther:
		w.EngineWhy = reasons.RestartEngine()
	case tui.EngineDown:
		w.EngineWhy = reasons.StartEngine()
		if EngineTraces != nil {
			left := EngineTraces(s.d.State)
			w.EngineEnded, w.EngineDownAt = howEnded(left, time.Now())
			stop, ran, err := left.LastStop()
			w.EngineRested = err == nil && ran && stop.Reason == spec.EngineStopRested
		}
	case tui.EngineUnread, tui.EngineUp, tui.EngineNeverRan:
	}
	if s.unread != "" {
		w.Unread = s.unread
		return w
	}
	projects, err := s.projects()
	if err != nil {
		w.Unread = cause(err)
		return w
	}
	for _, p := range projects {
		f := tui.Fleet{Name: p.Name, Here: s.here(p.File), Dir: tilde(s.d, filepath.Dir(p.File))}
		if p.Formation != nil {
			f.Names = p.Formation.AgentNames()
			f.Agents = len(f.Names)
			f.Log = len(p.Formation.RunLogs()) > 0
		}
		if p.Err != nil {
			f.Why, f.Detail = rosterWhy(p.File, p.Err.Error()), p.Err.Error()
		} else {
			f.File = p.File
		}
		if said, waits := nowline.LimitSaid(s.d.State, p.Name, time.Now()); waits {
			f.Forge = said
		}
		w.Fleets = append(w.Fleets, f)
	}
	if counts {
		s.count(ctx, &w)
		w.Computer = s.computer(ctx, len(w.Fleets) == 0)
	}
	return w
}

// cause is why the registry was not read, without the folder its error leads
// with, which on a narrow screen would cut the cause.
func cause(err error) string {
	if in := errors.Unwrap(err); in != nil {
		err = in
	}
	return account.Pathless(err)
}

// atLine is a roster error's file and line, before its words.
var atLine = regexp.MustCompile(`^([^\s:]+):(\d+): .*$`)

// rosterWhy is why the roster at file was not read, short enough for a row: its
// files named without their folder, and one that breaks at a line by that line
// alone. The fleet's own screen says the rest.
func rosterWhy(file, why string) string {
	dir := filepath.Dir(file)
	for _, d := range []string{dir + string(filepath.Separator), filepath.ToSlash(dir) + "/"} {
		why = strings.ReplaceAll(why, d, "")
	}
	first, _, _ := strings.Cut(why, "\n")
	return atLine.ReplaceAllString(first, "$1 line $2 doesn't read")
}

// projects is every fleet skein knows, as the registry opens them.
func (s *appSource) projects() ([]projectscope.Project, error) { return projectscope.Projects(s.d) }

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

// howEnded is how the Engine that is down stopped, a sentence for the app,
// and when, zero where its last run did not say: read from the file it left.
func howEnded(left spec.EngineTraces, now time.Time) (string, time.Time) {
	stop, ran, err := left.LastStop()
	switch {
	case err != nil:
		return "How it stopped is unread: " + strings.TrimSuffix(account.Pathless(err), ".") + ".", time.Time{}
	case !ran:
		return "", time.Time{}
	}
	at := stop.At.Local().Format("15:04")
	if stop.At.Local().Format(time.DateOnly) != now.Local().Format(time.DateOnly) {
		at = stop.At.Local().Format("2 Jan 15:04")
	}
	if stop.Restart {
		return "A restart stopped it at " + at + ", and it has not come up again.", stop.At
	}
	var says string
	switch stop.Reason {
	case spec.EngineStopRested:
		says = "It stopped by itself at " + at + ", after " + graceWords(stop.After) + " with nothing to do."
	case spec.EngineStopCommand:
		says = "A command stopped it at " + at + "."
	case spec.EngineStopSignal:
		says = "It was told to stop at " + at + "."
	case spec.EngineStopReplaced:
		says = "It stopped at " + at + ", because its program was replaced."
	case spec.EngineStopFailed:
		says = "It failed at " + at + "."
	default:
		return "It started at " + at + " and ended without saying why.", time.Time{}
	}
	return says, stop.At
}

// graceWords is an Engine's grace, "5m0s", in words where it is whole minutes.
func graceWords(after string) string {
	d, err := time.ParseDuration(after)
	if err != nil || d < time.Minute || d%time.Minute != 0 {
		return after
	}
	return plural(int(d/time.Minute), "minute", "minutes")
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

// tilde is dir as a person writes it, ~ and forward slashes under the home
// on every system, "" for the folder the app is in.
func tilde(d paths.Dirs, dir string) string {
	if dir == "." {
		return ""
	}
	return d.Tilde(dir)
}
