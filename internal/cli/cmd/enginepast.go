package cmd

// A read of the past (job history, usage, report, export) has no source but
// the Engine's databases, which only the Engine opens. A person's starts a
// stopped Engine as one step and says so in one line on stderr, before the
// answer; an agent's starts nothing and says the past is unread. A read of
// the present never starts it, and says nothing of it while nothing needs it.

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// pastDry is what a --dry-run of a read of the past says with the Engine down.
const pastDry = "unread: the Engine isn't running, and --dry-run starts nothing"

// pastUnread is what an agent's read of the past says with the Engine down.
const pastUnread = "unread: the Engine isn't running; a person's command starts it"

// wakeForPast finds the Engine up for a read that is nothing without it, or
// starts it for a person's, saying why in reads ("to read the history"),
// which quiet leaves out, as --json does. Under --dry-run
// nothing is started and the read ends as the Engine down ends. 0 where the read goes on: an Engine that
// answers, or whose answer is unread, which the read itself then says.
func wakeForPast(ctx context.Context, d paths.Dirs, reads string, quiet bool) int {
	code, err := wakeEngineFor(ctx, d, reads, quiet)
	if err != nil {
		return engineDown(err)
	}
	return code
}

// wakeForPart is wakeForPast for a read the Engine gives a part of (usage,
// report): an Engine that can't be started is said, with why and how to
// start it, and the read goes on, that part unread.
func wakeForPart(ctx context.Context, d paths.Dirs, reads string, quiet bool) int {
	code, err := wakeEngineFor(ctx, d, reads, quiet)
	if err != nil {
		ui.Aside("unread: " + err.Error())
	}
	return code
}

// wakeEngineFor is wakeForPast's start, its error why the Engine could not be
// started, and its code an agent's or a --dry-run's, which starts
// nothing. --quiet leaves the start's line out, never why a read is unread.
func wakeEngineFor(ctx context.Context, d paths.Dirs, reads string, quiet bool) (int, error) {
	if EngineDoor == nil || d.State == "" {
		return 0, nil
	}
	door := EngineDoor(d.State)
	if !errors.Is(door.Up(ctx), spec.ErrEngineDown) {
		return 0, nil
	}
	if agentEnv() != "" || ui.Run.DryRun {
		why := pastUnread
		if ui.Run.DryRun {
			why = pastDry
		}
		ui.Aside(why)
		return because(reasons.CauseEngineDown, ending.Code(ending.NotReady)), nil
	}
	began := time.Now()
	if err := bringUp(ctx, d, door, quietly{}); err != nil {
		return 0, err
	}
	if !quiet && !ui.Run.Quiet {
		ui.Aside(startedLine(reads, time.Since(began)))
	}
	return 0, nil
}

// startedLine says the Engine was started, for what where a read needed
// it, and how long that took.
func startedLine(reads string, took time.Duration) string {
	if reads != "" {
		reads = " " + reads
	}
	return "Engine started" + reads + " (" + seconds(took) + ")"
}

// settleEngineless gives each agent the stopped Engine alone left unknown,
// its session list read and holding no session of it, the state its own
// transcripts say: exited where it ever ran, not started where it never
// did. One the gathering found never ran is not started already, and has no
// context to read either. Whether a person holds it, or a start of it waits,
// only the Engine's databases say, so neither is guessed. Status alone reads
// it so: the plan starts nothing on a state it could not read.
func (r *StatusReport) settleEngineless(everRan func(agent string) spec.Tri) {
	if r.NoList != "" {
		return
	}
	for i := range r.Agents {
		a := &r.Agents[i]
		if !a.noSession || !a.ledgerDown && !engineDownIn(a.Why) {
			continue
		}
		if contract.State(a.State) == contract.NotStarted {
			a.rests = true
		}
		if contract.State(a.State) != contract.Unknown {
			continue
		}
		switch everRan(a.Name) {
		case spec.Unread: // a state not read is left as it is
		case spec.Yes:
			a.State, a.Why, a.rests = string(contract.Exited), "", true
		case spec.No:
			a.State, a.Why, a.rests = string(contract.NotStarted), "", true
		}
	}
}

// everRan is whether an agent of r has a transcript in its folder under any
// config home, Unread where that can't be read.
func (r *StatusReport) everRan(ctx context.Context, d paths.Dirs) func(agent string) spec.Tri {
	list := transcriptsUnder(d)
	return func(agent string) spec.Tri {
		at := slices.IndexFunc(r.cands, func(c contract.Candidate) bool { return c.Agent == agent && c.Dir != "" })
		if at < 0 {
			return spec.Unread
		}
		sessions, err := list(ctx, r.cands[at].Dir)
		switch {
		case len(sessions) > 0:
			return spec.Yes
		case err != nil:
			return spec.Unread
		}
		return spec.No
	}
}

// transcriptsUnder is observe.Sources.Transcripts over the machine's config
// homes, which are found once, at the first ask: most reads ask of no agent.
func transcriptsUnder(d paths.Dirs) func(ctx context.Context, dir string) ([]string, error) {
	var homes, unread []string
	return func(ctx context.Context, dir string) ([]string, error) {
		rd, err := spec.WiredTranscripts()
		if err != nil {
			return nil, err
		}
		if homes == nil {
			_, found, notRead, err := machineHomesIn(ctx, d)
			if err != nil {
				return nil, err
			}
			homes, unread = statusread.HomeDirs(found), notRead
		}
		main, _, err := rd.List(rd.Folders(homes, dir, ""))
		sessions := make([]string, 0, len(main))
		for _, f := range main {
			sessions = append(sessions, strings.TrimSuffix(filepath.Base(f.Path), ".jsonl"))
		}
		if len(unread) > 0 {
			err = errors.Join(err, errors.New(strings.Join(unread, "; "))) // a home not read may hold one
		}
		return sessions, err
	}
}

// needsEngine is whether anything in r needs the Engine up: an agent that
// runs, one queued, one that fell, which it starts again, or one whose
// state could not be read, which may be any of these. One unknown for how
// its last session ended alone runs nothing, so it needs no Engine, unless
// the Engine being down is what kept that unread: then it may have fallen.
func (r *StatusReport) needsEngine() bool {
	return slices.ContainsFunc(r.Agents, func(a AgentStatus) bool {
		s := contract.State(a.State)
		return s.Running() || s == contract.Queued || s == contract.StoppedUnexpectedly || s == contract.Unknown && (!a.gone || a.ledgerDown)
	})
}

// quietEngine takes out of r what says only that the Engine is down, its
// unread lines and its agents' notes, where nothing needs it: that is how it
// rests. It says whether the Engine rests so.
func (r *StatusReport) quietEngine() bool {
	if r.needsEngine() {
		return false
	}
	was := len(r.Unread)
	r.Unread = slices.DeleteFunc(r.Unread, engineDownIn)
	for i := range r.Agents {
		if a := &r.Agents[i]; engineDownIn(a.Note) {
			a.Note = strings.Join(slices.DeleteFunc(strings.Split(a.Note, "; "), engineDownIn), "; ")
		}
	}
	return len(r.Unread) < was
}

// engineDownIn is whether line says the Engine is down.
func engineDownIn(line string) bool { return strings.Contains(line, spec.ErrEngineDown.Error()) }
