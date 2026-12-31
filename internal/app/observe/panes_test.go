package observe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unsure is a launcher that can't say of agent's session whether it runs:
// it answers err, or, where that is nil, neither held nor gone.
type unsure struct {
	*fake.Launcher
	agent string
	err   error
}

func (u unsure) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	if h.Agent == u.agent {
		return spec.Holding{Is: spec.HoldUnread}, h, u.err
	}
	return u.Launcher.State(ctx, h)
}

// panes is what l says of each of agents it holds, by name, as a read of the
// fleet asks it: Held, then PanesOf.
func panes(ctx context.Context, l spec.Launcher, project string) (map[string]Pane, error) {
	held, err := Held(ctx, l, project)
	out := map[string]Pane{}
	for i, p := range PanesOf(ctx, l, held) {
		out[held[i].Agent] = p
	}
	return out, err
}

// Each agent's pane is as its launcher said it, with the launcher's own error
// where it could not say, and another fleet's agent of the same name is none
// of them.
//
// What it costs when this fails: an agent whose claude ended reads as one
// that runs, or one whose launcher did not answer reads as stopped and is
// started a second time.
func TestPanes(t *testing.T) {
	t.Parallel()
	refused := errors.New("the server refused")
	exit := func(n int) *int { return &n }
	// each is every pane held, with hub's as given
	each := func(hub Pane) map[string]Pane {
		return map[string]Pane{"hub": hub, "builder": {Hold: spec.Holding{Is: spec.HoldGone, Exit: exit(0)}}, "builder-2": {Hold: spec.Holding{Is: spec.HoldGone, Exit: exit(1)}}}
	}
	for _, c := range []struct {
		name string
		with func(*fake.Launcher) spec.Launcher
		want map[string]Pane
		err  error
	}{
		{"each as it is", func(f *fake.Launcher) spec.Launcher { return f }, each(Pane{Hold: spec.Holding{Is: spec.HoldHeld}}), nil},
		{"no list", func(f *fake.Launcher) spec.Launcher { f.Fail["list"] = refused; return f }, nil, refused},
		{"a launcher not run", func(f *fake.Launcher) spec.Launcher { f.Fail["list"] = spec.ErrNotRun; return f }, nil, nil},
		{"one not said", func(f *fake.Launcher) spec.Launcher { return unsure{f, "hub", refused} }, each(Pane{Err: refused}), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := fake.New()
			f.Fail = map[string]error{}
			for _, a := range []string{"hub", "builder", "builder-2"} {
				f.Hold("acme", a)
			}
			f.Hold("tidy", "builder-3") // another fleet's agent
			f.Exit("acme", "builder", 0)
			f.Exit("acme", "builder-2", 1)
			got, err := panes(t.Context(), c.with(f), "acme")
			if !errors.Is(err, c.err) || len(got) != len(c.want) {
				t.Errorf("%d panes, error %v, want %d, error %v: %v", len(got), err, len(c.want), c.err, got)
			}
			for a, want := range c.want {
				samePane(t, a, got[a], want)
			}
		})
	}
}

// samePane fails t where got, of what, is not want.
func samePane(t *testing.T, what string, got, want Pane) {
	t.Helper()
	if !errors.Is(got.Err, want.Err) || (got.Err == nil) != (want.Err == nil) {
		t.Errorf("%s: error %v, want %v", what, got.Err, want.Err)
	}
	if want.Err == nil && (got.Hold.Is != want.Hold.Is || !sameExit(got.Hold.Exit, want.Hold.Exit)) {
		t.Errorf("%s: %+v, want %+v", what, got.Hold, want.Hold)
	}
}

// A pane is read back from its agent's row as the launcher said it: gone
// however old the word is, held only while rounds go on, unread with the
// launcher's own reason, and of the run it was read in alone.
//
// What it costs when this fails: status calls an agent that crashed after
// the Engine's rounds stopped running, or calls a woken agent stopped for
// what the launcher said of the run before.
func TestAPaneIsReadBackFromItsRow(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 6, 3, 0, 0, 123456789, time.UTC)
	now, one, noAnswer := started.Add(time.Hour), 1, errors.New("no answer")
	held, gone := spec.Holding{Is: spec.HoldHeld}, spec.Holding{Is: spec.HoldGone, Exit: &one}
	on := observed.Round{Ended: now.Add(-2 * time.Minute), Late: 2 * time.Minute}
	off := observed.Round{Ended: now.Add(-2*time.Minute - time.Second), Late: 2 * time.Minute}
	for _, c := range []struct {
		name  string
		hold  spec.Holding
		run   time.Time
		round observed.Round
		want  Pane
	}{
		{"held, rounds going on", held, started, on, Pane{Hold: held}},
		{"held, the rounds late", held, started, off, Pane{Err: ErrPaneRow}},
		{"held, no round known", held, started, observed.Round{Late: time.Hour}, Pane{Err: ErrPaneRow}},
		{"gone, the rounds late", gone, started, off, Pane{Hold: gone}},
		{"held in the run before", held, started.Add(time.Minute), on, Pane{Err: ErrNoRound}},
		{"gone in the run before", gone, started.Add(time.Minute), on, Pane{Err: ErrNoRound}},
		{"no run", held, time.Time{}, on, Pane{Err: ErrNoRound}},
	} {
		row, _ := spec.AgentShown{Agent: "hub"}.With(spec.AgentShown{Agent: "hub", Pane: ShownPane(c.hold, nil, started)}, now)
		samePane(t, c.name, StoredPane(row.Pane, c.run, c.round, now), c.want)
	}
	for what, p := range map[string]*spec.ShownPane{"no answer": ShownPane(held, noAnswer, started), errNeither.Error(): ShownPane(spec.Holding{}, nil, started)} {
		row, _ := spec.AgentShown{Agent: "hub"}.With(spec.AgentShown{Agent: "hub", Pane: p}, now)
		if got := StoredPane(row.Pane, started, off, now); got.Err == nil || got.Err.Error() != what || errors.Is(got.Err, ErrPaneRow) {
			t.Errorf("a pane its launcher did not say reads %+v, want the launcher's own %q", got, what)
		}
	}
	for what, got := range map[string]Pane{
		"an agent with no row":     StoredPane(nil, started, on, now),
		"a pane and a run undated": StoredPane(ShownPane(held, nil, time.Time{}), time.Time{}, on, now),
	} {
		if !errors.Is(got.Err, ErrNoRound) {
			t.Errorf("%s reads %+v, want no round to have read it", what, got)
		}
	}
	row, _ := spec.AgentShown{Agent: "hub"}.With(spec.AgentShown{Agent: "hub", Pane: ShownPane(held, nil, started)}, now)
	if got := StoredPane(row.Pane, started, observed.Round{}, now); got.Err == nil || !strings.Contains(got.Err.Error(), "no round is known to have ended") {
		t.Errorf("a pane held, with no round known, reads %+v, and a year 1 in its words helps nobody", got)
	}
}

func sameExit(a, b *int) bool {
	return a == b || a != nil && b != nil && *a == *b
}
