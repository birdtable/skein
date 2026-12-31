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
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// markPanes takes from its row the pane of each agent the ledger says was
// started and that has no session record: at Claude's trust dialog, or read
// as stopped. Claude writes no record before its first session, so only the
// pane says whether its process runs (R5), as the fleet's last round heard it
// from the launcher, which is asked nothing here. One that ended at the trust
// dialog stopped before it had a conversation, said with the folder to
// trust, as the plan's restart says it (#130). One whose pane runs was
// never stopped: past bootGrace it is at a dialog Claude shows before a
// session, which only a person answers. One no round has read in this run is
// starting within bootGrace, and past it unknown, as is one whose row can't
// be read.
func markPanes(ctx context.Context, f *roster.Formation, r *StatusReport) {
	at := panesToRead(r)
	if len(at) == 0 {
		return
	}
	pane := panesShown(ctx, r.dirs, f)
	for _, a := range at {
		p := pane(a)
		if errors.Is(p.Err, observe.ErrNoRound) && time.Since(a.started) < bootGrace {
			p = observe.Pane{Hold: spec.Holding{Is: spec.HoldHeld}}
		}
		markPane(a, p.Hold, p.Err)
		a.Note = lifecycle.UntilBind(a.State, a.Note, func() (int, error) { return lifecycle.Held(r.dirs, f.Project, a.Name) })
	}
}

// panesShown is each agent's pane as its row holds it (observe.StoredPane),
// the fleet's rows read in one call.
func panesShown(ctx context.Context, d paths.Dirs, f *roster.Formation) func(*AgentStatus) observe.Pane {
	rows, err := shownRows(ctx, d, f.Project)
	if err != nil {
		return func(*AgentStatus) observe.Pane {
			return observe.Pane{Err: fmt.Errorf("%w: %w", observe.ErrPaneRow, err)}
		}
	}
	round, err := lastRoundOf(d, f)
	now := time.Now()
	return func(a *AgentStatus) observe.Pane {
		var p *spec.ShownPane
		if i := slices.IndexFunc(rows, func(s spec.AgentShown) bool { return s.Agent == a.Name }); i >= 0 {
			p = rows[i].Pane
		}
		got := observe.StoredPane(p, a.started, round, now)
		if err != nil && got.Err == nil && got.Hold.Is == spec.HoldHeld {
			return observe.Pane{Err: fmt.Errorf("%w: the last round: %w", observe.ErrPaneRow, err)}
		}
		return got
	}
}

// shownRows is what the Engine holds of project's agents.
func shownRows(ctx context.Context, d paths.Dirs, project string) ([]spec.AgentShown, error) {
	if EngineShown == nil {
		return nil, errors.New("no skein-engine is wired")
	}
	ctx, cancel := context.WithTimeout(ctx, readingPutWithin)
	defer cancel()
	return EngineShown(d.State).AgentsShown(ctx, project)
}

// lastRoundOf is when f's last round ended and how old it may be before a
// pane it read as running is not taken: two safety rounds, and paneLate at
// least, which is all a fleet with its safety rounds off has.
func lastRoundOf(d paths.Dirs, f *roster.Formation) (observe.Round, error) {
	r := observe.Round{Late: paneLate}
	if m, err := thisMachineConfig(d); err == nil {
		if every := safetyOf(m.Engine, f); every != plan.NoFloor {
			r.Late = max(paneLate, 2*every)
		}
	}
	if statusread.Rounds == nil {
		return r, errors.New("no reader is wired")
	}
	var err error
	r.Ended, err = statusread.Rounds(d.State, f.Project)
	return r, err
}

// paneLate is the least time without a round before a stored pane that was
// running is no longer known to be.
const paneLate = 2 * time.Minute

// statusLaunchers is f's config and the launcher its agents run in.
func statusLaunchers(f *roster.Formation, d paths.Dirs) (*roster.Tree, spec.Launcher, error) {
	mf, _ := machine.ConfigPath(d) //nolint:errcheck // no machine.toml is no machine level
	t, err := rostertree.LoadKept(rostertree.Paths{Roster: f.Path(), Machine: mf, Dirs: d})
	if err != nil {
		return nil, nil, err
	}
	l, err := projectLaunchers(d, t)
	return t, l, err
}

// markOrca says on r that Orca is not running, for a fleet with an agent in
// it: an agent's state is Claude's own word (R5), and reads idle all the same.
// Only a fleet that uses Orca asks it anything.
func markOrca(ctx context.Context, d paths.Dirs, f *roster.Formation, r *StatusReport) {
	r.OrcaDown = ""
	t, l, err := statusLaunchers(f, d)
	if err == nil && slices.Contains(t.Launchers().Names, "orca") {
		r.OrcaDown = orcaDown(ctx, l, f.Project)
	}
}

// orcaDown is the line where l's list of project finds Orca down, else "".
func orcaDown(ctx context.Context, l spec.Launcher, project string) string {
	if _, err := l.List(ctx, project); !errors.Is(err, spec.ErrOrcaDown) {
		return ""
	}
	return "Orca isn't running: skein can't start, pause or stop its agents until it is."
}

// panesToRead are the agents in r whose state only their pane can say:
// started by skein, with no session record, at the trust dialog or read as
// stopped. The plan reads them from the launcher and status from the row that
// reading left, so both go by one launcher's word (#199).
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

func atTrust(a *AgentStatus) bool {
	return a.State == string(contract.WaitingOnYou) && strings.HasPrefix(a.Note, state.NeedTrust)
}

// markPane is markPanes' answer for one agent, from what its launcher said.
func markPane(a *AgentStatus, hold spec.Holding, err error) {
	defer keepResumed(a)
	row := AgentStatus{agentRun: a.agentRun, State: a.State, Why: a.Why, Note: a.shown.Note, started: a.started}
	paneSays(&row, hold, err)
	paneSays(a, hold, err)
	if row.State != a.shown.State || row.Note != a.shown.Note {
		a.shown = spec.ShownState{State: row.State, Why: row.Why, Note: row.Note}
	}
}

// paneSays is a's state and note as its launcher's word leaves them.
func paneSays(a *AgentStatus, hold spec.Holding, err error) {
	trust := atTrust(a)
	switch {
	case err != nil && trust:
		a.State, a.Why = string(contract.Unknown), "at Claude's trust dialog unless its process ended, and "+paneUnread(err)
	case err != nil:
		a.State, a.Why = string(contract.Unknown), "no session record, and whether its pane still runs "+paneUnread(err)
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
		a.State, a.Note = string(contract.WaitingOnYou), contract.AtDialog
	}
}

// paneUnread is who did not say whether a pane runs, and why.
func paneUnread(err error) string {
	if errors.Is(err, observe.ErrPaneRow) {
		return err.Error()
	}
	return "the launcher could not say: " + err.Error()
}

// markDrift sets each running agent's Config from its binding's hash and
// the roster's now. A tree that won't load leaves every mark unread.
func markDrift(ctx context.Context, f *roster.Formation, r *StatusReport) {
	mf, _ := machine.ConfigPath(r.dirs) //nolint:errcheck // no machine.toml is no machine level
	t, terr := rostertree.LoadKept(rostertree.Paths{Roster: f.Path(), Machine: mf, Dirs: r.dirs})
	for i := range r.Agents {
		a := &r.Agents[i]
		if !contract.State(a.State).Running() {
			continue
		}
		b, err := bound.Read(ctx, r.dirs, f.Project, a.Name)
		switch {
		case err != nil:
			continue
		case terr != nil:
			a.Config = &roster.Drift{Started: b.Config, Unread: terr.Error()}
		default:
			d := startconfig.DriftOf(ctx, t, a.Name, b.Config)
			a.Config = &d
		}
	}
}
