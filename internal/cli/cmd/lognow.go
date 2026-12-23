package cmd

// skein log now: the caller's NOW line on its team's run log. The command
// runs no git and calls no forge: a dry run says the line and the file, and
// the apply hands it to the fleet's worker under the Engine, which writes
// it as the caller, in the door's order, through the forge's one write to
// the run log. A line no worker takes is kept on the machine for the next. A seat on a stale base, or with no push right of its
// own, still lands its line.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// LogNowOptions is what `skein log now` was given. BodyFile is the line's
// file, "-" for stdin, in place of Text. FromFile says Text was read from
// one, as the worker is told: the text is then said nowhere.
type LogNowOptions struct {
	File, Text, BodyFile string
	FromFile             bool
}

// logNowClock and logNowForge are the time the line says and the forge it
// is written through: test seams.
var (
	logNowClock = time.Now         //nolint:gochecknoglobals // test seam
	logNowForge = watch.WiredForge //nolint:gochecknoglobals // test seam: a test hands in a fake forge
	logNowAgent = agentEnv         //nolint:gochecknoglobals // test seam: a test names the agent without the environment
)

const (
	argText     = "text"
	argFromFile = "from_file"
)

// maxNowLine is the most bytes a NOW line holds, given either way.
const maxNowLine = 8 << 10

// LogNow writes the caller's NOW line, o.Text, to its team's run log.
func LogNow(ctx context.Context, o LogNowOptions) int {
	fl, code := startFleet(ctx, o.File)
	if fl == nil {
		return code
	}
	who, w := logNowCaller(ctx)
	if who == "" {
		return ending.As(ending.Refused, closedTo(w, ui.Refused("a NOW line is an agent's, and this is not run by one: skein sets SKEIN_AGENT in every session it starts")))
	}
	a, ok := fl.Roster.Agent(who)
	if !ok {
		return ending.As(ending.Refused, closedTo(w, ui.Refused(who+" is not in the roster, so it has no run log")))
	}
	r, at, ok := fl.Roster.RunsFor(a.Team)
	if !ok {
		return ending.As(ending.Refused, closedTo(w, ui.Refused("the roster sets no [runs], so "+who+" has no run log to write to")))
	}
	text, why := nowText(o)
	if why != "" {
		return ending.As(ending.Refused, closedTo(w, ui.Refused(why)))
	}
	fromFile := o.FromFile || o.BodyFile != ""
	keep := nowline.Digest(who, text)
	if con.DryRun() {
		l := nowline.Plan(nowline.Runs{Repo: r.Repo, Folder: r.Folder()}, nowline.Ask{Who: who, Text: text, At: logNowClock()})
		said, given := l.Text, strconv.Quote(text)
		if fromFile {
			said, given = fmt.Sprintf("a line of %d bytes from the file, not shown", len(text)), "--body-file "+strconv.Quote(o.BodyFile)
		}
		con.Change("write to %s, %s (%s, or its team's folder where the team's log for the day is there): %s", l.Repo, l.File, at, said)
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Expand(names.Tool+" {log} now "+given+" --apply"))))
	}
	if w != nil {
		if keep != w.digest {
			w.moved = true
			return ending.As(ending.NotReady, closedTo(w, ui.Refused("the line handed on is not the line asked for, so nothing was written: run it again").Because(reasons.CauseFleetMoved)))
		}
		return writeNow(ctx, w, nowRuns(fl, r.Repo, r.Folder()), nowline.Ask{Team: a.Team, Who: who, Text: text}, fromFile)
	}
	runs, ask := nowRuns(fl, r.Repo, r.Folder()), nowline.Ask{Team: a.Team, Who: who, Text: text, At: logNowClock()}
	door := commandDoor(ctx, fl)
	if door == nil {
		return nowHeld(runs, ask, "the fleet's worker under the Engine writes it, and none is reached from here")
	}
	c := spec.EngineCommand{Command: logNowCommand, Caller: who, Plan: keep, Fleet: fl.Roster.Project, File: rosterPath(fl.Roster),
		Args: map[string]string{argText: text, argConfig: fl.Dirs.Config, argRuntimeHome: runtimeHome(ctx, fl.Dirs.Home)}}
	if fromFile {
		c.Args[argFromFile] = "true"
	}
	done, handed, err := handUp(ctx, fl, door, c, 1)
	switch handed {
	case enginecmd.Untaken, enginecmd.NoWorker:
		return nowHeld(runs, ask, strings.TrimPrefix(err.Error(), enginecmd.ErrUntaken.Error()+": "))
	case enginecmd.NotAnswered:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		return ending.As(ending.NotReady, closedTo(w, ui.Refused("the Engine took this and has not said it is done: read "+r.Repo+"'s run log to see whether the line landed").Because(sentCause(err))))
	case enginecmd.Done:
	}
	return applied(done)
}

// logNowCommand is the worker's name for a NOW line handed to it.
const logNowCommand = "log-now"

// logNowFromArgs is a NOW line handed to the worker.
func logNowFromArgs(ctx context.Context, file string, args map[string]string) int {
	return LogNow(ctx, LogNowOptions{File: file, Text: args[argText], FromFile: args[argFromFile] != ""})
}

// nowRuns is fl's run logs in folder of repo, as its worker writes them.
func nowRuns(fl *crew, repo, folder string) nowline.Runs {
	return nowline.Keeping(nowline.Runs{Repo: repo, Folder: folder, Retries: fl.Roster.PushRetries(), Budget: fl.Roster.RunLogBudget()}, fl.Dirs.State, fl.Roster.Project)
}

// writeNow is the worker's write of a's line for w, through the forge: held for
// the worker's writer, where it runs one (nowline.Writing).
func writeNow(ctx context.Context, w *acting, r nowline.Runs, a nowline.Ask, fromFile bool) int {
	forge := logNowForge()
	if forge == nil {
		return ending.As(ending.Failed, closedTo(w, ui.Refused("no forge is wired in the Engine's worker, so "+r.Repo+"'s run log can't be written")))
	}
	a.At = logNowClock()
	r.Say = warned
	l, commit, err := nowline.Send(ctx, forge, r, a)
	if fromFile {
		// The worker's output is the Engine's log.
		l.Text = "the line from the file"
	}
	return nowWritten(w, r, l, commit, err)
}
