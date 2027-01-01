package cmd

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// markPanes takes from its row the pane of each agent the ledger says was
// started and that has no session record: at Claude's trust dialog, or read
// as stopped. The row holds what the fleet's last round heard from the
// launcher, which is asked nothing here; what it says of the agent's state is
// observe.PaneSays, as in the app.
func markPanes(ctx context.Context, f *roster.Formation, r *StatusReport) {
	at := panesToRead(r)
	if len(at) == 0 {
		return
	}
	row := panesShown(ctx, r.dirs, f)
	for _, a := range at {
		p := observe.PaneOfRow(row(a.Name), a.started)
		markPane(a, p.Hold, p.Err)
		a.Note = lifecycle.UntilBind(a.State, a.Note, func() (int, error) { return lifecycle.Held(r.dirs, f.Project, a.Name) })
	}
}

// panesShown is what each agent's pane is read from, the fleet's rows read in
// one call.
func panesShown(ctx context.Context, d paths.Dirs, f *roster.Formation) func(agent string) observed.PaneRow {
	rows, err := shownRows(ctx, d, f.Project)
	of := observed.PaneRow{Unread: err, Now: time.Now(), Grace: bootGrace}
	if err == nil {
		of.Last, of.LastUnread = lastRoundOf(d, f)
	}
	return func(agent string) observed.PaneRow {
		r := of
		if i := slices.IndexFunc(rows, func(s spec.AgentShown) bool { return s.Agent == agent }); i >= 0 {
			r.Pane = rows[i].Pane
		}
		return r
	}
}

// shownRows is what the Engine holds of project's agents.
func shownRows(ctx context.Context, d paths.Dirs, project string) ([]spec.AgentShown, error) {
	if EngineShown == nil {
		return nil, errors.New("no " + spec.EngineTitle + " is wired")
	}
	ctx, cancel := context.WithTimeout(ctx, readingPutWithin)
	defer cancel()
	return EngineShown(d.State).AgentsShown(ctx, project)
}

// lastRoundOf is when f's last round ended and how old it may be before a
// pane it read as running is not taken: two safety rounds, and paneLate at
// least, which is all a fleet with its safety rounds off has.
func lastRoundOf(d paths.Dirs, f *roster.Formation) (observed.Round, error) {
	r := observed.Round{Late: paneLate}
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
		if a := &r.Agents[i]; observe.NeedsPane(derivedOf(a, a.Note), a.started) {
			at = append(at, a)
		}
	}
	return at
}

// bootGrace is observed.BootGrace.
var bootGrace = observed.BootGrace //nolint:gochecknoglobals // a var for the tests, which set no clock

// derivedOf is a's state with note, as observe takes one.
func derivedOf(a *AgentStatus, note string) contract.Derived {
	return contract.Derived{State: contract.State(a.State), Why: a.Why, Note: note}
}

// markPane is a's state and note, and its row's, as its launcher's word
// leaves them.
func markPane(a *AgentStatus, hold spec.Holding, err error) {
	defer keepResumed(a)
	pane, young := observe.Pane{Hold: hold, Err: err}, time.Since(a.started) < bootGrace
	row := observe.PaneSays(derivedOf(a, a.shown.Note), pane, young)
	d := observe.PaneSays(derivedOf(a, a.Note), pane, young)
	a.State, a.Why, a.Note = string(d.State), d.Why, d.Note
	if string(row.State) != a.shown.State || row.Note != a.shown.Note {
		a.shown = spec.ShownState{State: string(row.State), Why: row.Why, Note: row.Note}
	}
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
