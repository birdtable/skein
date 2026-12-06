package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// markPanes asks the launcher about each agent the ledger says was started
// and that has no session record: at Claude's trust dialog, or read as
// stopped. Claude writes no record before its first session, so only the
// pane says whether its process runs (R5). One that ended at the trust
// dialog stopped before it had a conversation, said with the folder to
// trust, as the plan's restart says it (#130). One whose pane runs was
// never stopped: past bootGrace it is at a dialog Claude shows before a
// session, which only a person answers. A launcher that can't be asked
// leaves the agent unknown.
func markPanes(ctx context.Context, f *formation.Formation, r *StatusReport) {
	at := panesToRead(r)
	if len(at) == 0 {
		return
	}
	mf, _ := machine.ConfigPath(r.dirs) //nolint:errcheck // no machine.toml is no machine level
	t, err := config.Load(config.Paths{Roster: f.Path(), Machine: mf, Dirs: r.dirs})
	var l spec.Launcher
	if err == nil {
		l, err = projectLaunchers(r.dirs, t)
	}
	var held []spec.Handle
	if err == nil {
		if held, err = l.List(ctx, f.Project); errors.Is(err, spec.ErrNotRun) || errors.Is(err, spec.ErrNotBuilt) {
			held, err = nil, nil
		}
	}
	for _, a := range at {
		hold, err := spec.Holding{Is: spec.HoldGone}, err
		if i := slices.IndexFunc(held, func(h spec.Handle) bool { return h.Agent == a.Name }); err == nil && i >= 0 {
			if hold, _, err = l.State(ctx, held[i]); err == nil && hold.Is == spec.HoldUnread {
				err = errors.New("it read neither held nor gone")
			}
		}
		markPane(a, hold, err)
		a.Note = lifecycle.UntilBind(a.State, a.Note, func() (int, error) { return lifecycle.Held(r.dirs, f.Project, a.Name) })
	}
}

// panesToRead are the agents in r whose state only their pane can say:
// started by skein, with no session record, at the trust dialog or read as
// stopped. status and the plan both read them, from one launcher's word
// (#199).
func panesToRead(r *StatusReport) []*AgentStatus {
	var at []*AgentStatus
	for i := range r.Agents {
		if a := &r.Agents[i]; !a.started.IsZero() && (a.State == string(contract.StoppedUnexpectedly) || atTrust(a)) {
			at = append(at, a)
		}
	}
	return at
}

// bootGrace is how long a started agent's running pane with no session
// record reads as starting before it reads as waiting at a dialog. A var
// for the tests.
var bootGrace = 30 * time.Second

// AtDialog is the note on an agent whose pane runs and whose Claude has no
// session yet: it waits at a dialog before its first prompt.
const AtDialog = "its pane runs and Claude has no session yet: answer the dialog in its pane"

func atTrust(a *AgentStatus) bool {
	return a.State == string(contract.WaitingOnYou) && strings.HasPrefix(a.Note, state.NeedTrust)
}

// markPane is markPanes' answer for one agent, from what its launcher said.
func markPane(a *AgentStatus, hold spec.Holding, err error) {
	defer keepResumed(a)
	trust := atTrust(a)
	switch {
	case err != nil && trust:
		a.State, a.Why = string(contract.Unknown), "at Claude's trust dialog unless its process ended, and the launcher could not say: "+err.Error()
	case err != nil:
		a.State, a.Why = string(contract.Unknown), "no session record, and whether its pane still runs the launcher could not say: "+err.Error()
	case hold.Is == spec.HoldGone && trust:
		ended := "its process ended"
		if hold.Exit != nil {
			ended = fmt.Sprintf("its process exited %d", *hold.Exit)
		}
		a.State, a.Note = string(contract.StoppedUnexpectedly), ended+" before it had a conversation; "+a.Note
	case hold.Is == spec.HoldGone && !trust && a.State == string(contract.StoppedUnexpectedly) && hold.Exit != nil && *hold.Exit == 0:
		// A clean exit with no stand-down asked is the agent's own end, as the
		// plan reads it (#145), not a crash.
		a.State, a.Note = string(contract.Exited), "its process exited 0 on its own"
	case hold.Is == spec.HoldHeld && !trust && time.Since(a.started) < bootGrace:
		a.State, a.Note = string(contract.Starting), ""
	case hold.Is == spec.HoldHeld && !trust:
		a.State, a.Note = string(contract.WaitingOnYou), AtDialog
	}
}

// lastStart is when the ledger last started, resumed or adopted agent.
func lastStart(lines []ledger.Line, agent string) time.Time {
	var at time.Time
	for _, l := range lines {
		if l.Agent == agent && (l.Action == ledger.Started || l.Action == ledger.Resumed || l.Action == ledger.Adopted) {
			at = l.At
		}
	}
	return at
}

// markDrift sets each running agent's Config from its binding's hash and
// the roster's now. A tree that won't load leaves every mark unread.
func markDrift(f *formation.Formation, r *StatusReport) {
	mf, _ := machine.ConfigPath(r.dirs) //nolint:errcheck // no machine.toml is no machine level
	t, terr := config.Load(config.Paths{Roster: f.Path(), Machine: mf, Dirs: r.dirs})
	for i := range r.Agents {
		a := &r.Agents[i]
		if !contract.State(a.State).Running() {
			continue
		}
		b, err := bound.Read(r.dirs, f.Project, a.Name)
		switch {
		case err != nil:
			continue
		case terr != nil:
			a.Config = &config.Drift{Started: b.Config, Unread: terr.Error()}
		default:
			d := config.DriftOf(t, a.Name, b.Config)
			a.Config = &d
		}
	}
}
