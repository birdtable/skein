package cmd

// skein log now: the caller's NOW line on its team's run log. The command
// runs no git and calls no forge: a dry run says the line and the file, and
// the apply hands it to the fleet's worker under the Engine, which writes
// it as the caller, in the door's order, through the forge's one write to
// the run log. A seat on a stale base, or with no push right of its
// own, still lands its line.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// LogNowOptions is what `skein log now` was given.
type LogNowOptions struct {
	File, Text string
}

// logNowClock and logNowForge are the time the line says and the forge it
// is written through: test seams.
var (
	logNowClock = time.Now         //nolint:gochecknoglobals // test seam
	logNowForge = watch.WiredForge //nolint:gochecknoglobals // test seam: a test hands in a fake forge
	logNowAgent = agentEnv         //nolint:gochecknoglobals // test seam: a test names the agent without the environment
)

const argText = "text"

// LogNow writes the caller's NOW line, o.Text, to its team's run log.
func LogNow(ctx context.Context, o LogNowOptions) int {
	fl, code := startFleet(o.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if fl == nil {
		return code
	}
	who := logNowAgent()
	if who == "" {
		return ending.As(ending.Refused, closed(ui.Refused("a NOW line is an agent's, and this is not run by one: skein sets SKEIN_AGENT in every session it starts")))
	}
	a, ok := fl.Roster.Agent(who)
	if !ok {
		return ending.As(ending.Refused, closed(ui.Refused(who+" is not in the roster, so it has no run log")))
	}
	r, at, ok := fl.Roster.RunsFor(a.Team)
	if !ok {
		return ending.As(ending.Refused, closed(ui.Refused("the roster sets no [runs], so "+who+" has no run log to write to")))
	}
	text := strings.TrimSpace(o.Text)
	if text == "" || strings.ContainsAny(text, "\r\n") {
		return ending.As(ending.Refused, closed(ui.Refused("a NOW line is one line of text: give what you are doing, citing a ticket, a sha or a decision")))
	}
	keep := logNowDigest(who, text)
	if con.DryRun() {
		l := nowline.Plan(nowline.Runs{Repo: r.Repo, Folder: r.Folder()}, nowline.Ask{Who: who, Text: text, At: logNowClock()})
		con.Change("write to %s, %s (%s, or its team's folder where the team's log for the day is there): %s", l.Repo, l.File, at, l.Text)
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Expand(names.Tool+" {log} now "+strconv.Quote(text)+" --apply"))))
	}
	if w := act.Load(); w != nil {
		if keep != w.digest {
			w.moved = true
			return ending.As(ending.NotReady, closed(ui.Refused("the line handed on is not the line asked for, so nothing was written: run it again")))
		}
		return writeNow(ctx, nowline.Runs{Repo: r.Repo, Folder: r.Folder(), Retries: fl.Roster.PushRetries(), Budget: fl.Roster.RunLogBudget()}, a.Team, who, text)
	}
	door := commandDoor(fl)
	if door == nil {
		return ending.As(ending.NotReady, closed(ui.Refused("the run log is written by the fleet's worker under the Engine, and this fleet has none: "+names.Expand(names.Tool+" {engine} start"))))
	}
	c := spec.EngineCommand{Command: logNowCommand, Caller: who, Plan: keep, Fleet: fl.Roster.Project, File: rosterPath(fl.Roster),
		Args: map[string]string{argText: text, argConfig: fl.Dirs.Config, argRuntimeHome: runtimeHome(fl.Dirs.Home)}}
	done, handed, err := handUp(ctx, fl, door, c, 1)
	switch handed {
	case enginecmd.Untaken:
		return tookNone(err)
	case enginecmd.NoWorker:
		return engineDown(err)
	case enginecmd.NotAnswered:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		return ending.As(ending.NotReady, closed(ui.Refused("the Engine took this and has not said it is done: read "+r.Repo+"'s run log to see whether the line landed")))
	case enginecmd.Done:
	}
	return applied(done)
}

// logNowCommand is the worker's name for a NOW line handed to it.
const logNowCommand = "log-now"

// logNowFromArgs is a NOW line handed to the worker.
func logNowFromArgs(ctx context.Context, file string, args map[string]string) int {
	return LogNow(ctx, LogNowOptions{File: file, Text: args[argText]})
}

// logNowDigest is what the worker holds a handed line to: who and the text.
func logNowDigest(who, text string) string {
	h := sha256.Sum256([]byte(names.Log + " now\x00" + who + "\x00" + text))
	return hex.EncodeToString(h[:8])
}

// writeNow is the worker's write of who's line, through the forge.
func writeNow(ctx context.Context, r nowline.Runs, team, who, text string) int {
	forge := logNowForge()
	if forge == nil {
		return ending.As(ending.Failed, closed(ui.Refused("no forge is wired in the Engine's worker, so "+r.Repo+"'s run log can't be written")))
	}
	l, commit, err := nowline.Write(ctx, forge, r, nowline.Ask{Team: team, Who: who, Text: text, At: logNowClock()})
	switch {
	case errors.Is(err, spec.ErrNotBuilt):
		return ending.As(ending.Failed, closed(ui.Refused("the forge "+r.Repo+" is on does not write a run log: not supported, and nothing was written")))
	case err != nil:
		return ending.As(ending.Failed, closed(ui.Refused("the line was not written: "+err.Error())))
	}
	return closed(ui.Done(fmt.Sprintf("%s in %s at %s: %s", l.File, l.Repo, commit[:min(len(commit), 12)], l.Text)))
}
