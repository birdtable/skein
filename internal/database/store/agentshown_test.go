//go:build cgo

package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// shownOf is what w holds of acme's agents, by name.
func shownOf(t *testing.T, w *Writer) map[string]spec.AgentShown {
	t.Helper()
	rows, err := w.AgentsShown(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]spec.AgentShown{}
	for _, r := range rows {
		out[r.Agent] = r
	}
	return out
}

// A shownFleet is acme's database, with what its writer announced.
type shownFleet struct {
	w    *Writer
	mu   sync.Mutex
	told []string
}

func openShown(t *testing.T, dirs paths.Dirs) *shownFleet {
	t.Helper()
	w, err := OpenFleetWriter(t.Context(), dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	f := &shownFleet{w: w}
	w.Announce(func(moved []spec.Moved) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, m := range moved {
			f.told = append(f.told, m.Table+" "+m.Agent)
		}
	})
	return f
}

// show keeps shown, and fails t where it is refused.
func (f *shownFleet) show(t *testing.T, shown ...spec.AgentShown) {
	t.Helper()
	if err := f.w.ShowAgents(t.Context(), "acme", shown); err != nil {
		t.Fatal(err)
	}
}

// announced fails t where what was announced since the last call is not want.
func (f *shownFleet) announced(t *testing.T, what string, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.told, want) {
		t.Errorf("%s: announced %q, want %q", what, f.told, want)
	}
	f.told = nil
}

// anHourAgo has every held value written an hour earlier, so that a time
// written now differs from it.
func (f *shownFleet) anHourAgo(t *testing.T) {
	t.Helper()
	if _, err := f.w.s.db.ExecContext(t.Context(), `UPDATE agent_shown SET state_at = state_at - INTERVAL 1 HOUR,
		context_at = context_at - INTERVAL 1 HOUR, work_at = work_at - INTERVAL 1 HOUR, need_at = need_at - INTERVAL 1 HOUR,
		pane_at = pane_at - INTERVAL 1 HOUR`); err != nil {
		t.Fatal(err)
	}
}

// wholeShown is agent with all five values told.
func wholeShown(agent string, since time.Time) spec.AgentShown {
	used, dirty, exit := 0, 2, 0 // 0 used and an exit of 0 are readings, and unread is none
	return spec.AgentShown{
		Agent:   agent,
		State:   &spec.ShownState{State: "waiting on you", Why: "the hook said it", Note: "permission prompt", Asks: "Bash", Source: "hooks", Since: since},
		Context: &spec.ShownContext{Used: &used, Limit: 200_000},
		Work:    &spec.ShownWork{Dirty: &dirty, Why: "no upstream"},
		Need:    &spec.ShownNeed{Need: "permission prompt", Why: "Bash"},
		Pane:    &spec.ShownPane{Pane: spec.PaneGone, Exit: &exit, Started: since},
	}
}

// untimed is s with no time of writing, each of which must be set.
func untimed(t *testing.T, s spec.AgentShown) spec.AgentShown {
	t.Helper()
	if s.State == nil || s.Context == nil || s.Work == nil || s.Need == nil || s.Pane == nil {
		t.Fatalf("%s is shown as %+v, want all five values", s.Agent, s)
	}
	st, c, wk, n, p := *s.State, *s.Context, *s.Work, *s.Need, *s.Pane
	for _, at := range []*time.Time{&st.At, &c.At, &wk.At, &n.At, &p.At} {
		if at.IsZero() {
			t.Errorf("%s has a value with no time of writing: %+v %+v %+v %+v %+v", s.Agent, st, c, wk, n, p)
		}
		*at = time.Time{}
	}
	return spec.AgentShown{Agent: s.Agent, State: &st, Context: &c, Work: &wk, Need: &n, Pane: &p}
}

// What a screen shows of an agent is written when it changes and only then:
// told again as it is, nothing is written and nothing announced; and one
// agent's change writes that agent's row, and in it that value alone.
//
// What it costs when this fails: a quiet fleet writes each round, or a screen
// says a value is fresh that nobody read again.
func TestWhatIsShownOfAnAgentIsWrittenAsItChanges(t *testing.T) {
	t.Parallel()
	f := openShown(t, paths.Dirs{State: isolate.TempDir(t)})
	since := at0(t).Add(1234567 * time.Nanosecond)

	f.show(t, wholeShown("hub", since), wholeShown("builder-2", since))
	f.announced(t, "two agents first shown", "agent_shown hub", "agent_shown builder-2")
	f.anHourAgo(t)
	first := shownOf(t, f.w)
	hub := first["hub"]
	if got, want := untimed(t, hub), wholeShown("hub", since.UTC().Truncate(time.Millisecond)); !reflect.DeepEqual(got, want) {
		t.Errorf("hub is shown as %+v %+v %+v %+v %+v, want what was told", got.State, got.Context, got.Work, got.Need, got.Pane)
	}

	f.show(t, wholeShown("hub", since), wholeShown("builder-2", since))
	f.show(t, spec.AgentShown{Agent: "hub"})
	f.announced(t, "the same told again")
	if again := shownOf(t, f.w); !reflect.DeepEqual(again, first) {
		t.Errorf("the same told again moved the rows: %+v, want %+v", again, first)
	}

	f.show(t, spec.AgentShown{Agent: "hub", Need: &spec.ShownNeed{}})
	f.announced(t, "one value of one agent", "agent_shown hub")
	next := shownOf(t, f.w)
	need := next["hub"].Need
	if need == nil || need.Need != "" || !need.At.After(hub.Need.At) {
		t.Fatalf("hub needs nothing now and is shown as needing %+v", need)
	}
	hub.Need = need
	first["hub"] = hub
	if !reflect.DeepEqual(next, first) {
		t.Errorf("hub's need alone went, and the rows are %+v, want %+v", next, first)
	}
}

// One agent whose values can't be kept spoils no other's, and the rows are
// there when the database is opened again.
//
// What it costs when this fails: one agent's fault blanks the fleet, or a
// restarted Engine shows nothing until its first round.
func TestWhatIsShownOutlivesABadAgentAndARestart(t *testing.T) {
	t.Parallel()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	f := openShown(t, dirs)
	f.show(t, wholeShown("hub", at0(t)), wholeShown("builder-2", at0(t)))
	f.announced(t, "two agents first shown", "agent_shown hub", "agent_shown builder-2")
	f.show(t, wholeShown("gone", at0(t)))
	f.announced(t, "a third agent", "agent_shown gone")
	if err := f.w.DropShown(t.Context(), "acme", []string{"gone", "never"}); err != nil {
		t.Fatal(err)
	}
	f.announced(t, "a drop of it and of one with no row", "agent_shown gone")
	if err := f.w.DropShown(t.Context(), "tidy", []string{"hub"}); err != nil {
		t.Fatal(err)
	}
	f.announced(t, "a drop of another fleet's agent")
	first := shownOf(t, f.w)
	if len(first) != 2 {
		t.Errorf("one of three dropped, and the rows are %+v", first)
	}

	err := f.w.ShowAgents(t.Context(), "acme", []spec.AgentShown{
		{Agent: "hub", Work: &spec.ShownWork{}}, // unread, and no word why
		{Agent: "builder-2", State: &spec.ShownState{State: "idle"}},
	})
	if !errors.Is(err, spec.ErrRefusedRow) || !strings.Contains(err.Error(), `"hub"`) || strings.Contains(err.Error(), "builder-2") {
		t.Errorf("an agent unread for no reason: %v, want hub refused by name and builder-2 not", err)
	}
	f.announced(t, "one of two that can't be kept", "agent_shown builder-2")
	last := shownOf(t, f.w)
	if last["builder-2"].State.State != "idle" || !reflect.DeepEqual(last["hub"], first["hub"]) {
		t.Errorf("after one refused: %+v", last)
	}

	if err := f.w.Close(); err != nil {
		t.Fatal(err)
	}
	again := openShown(t, dirs)
	if got := shownOf(t, again.w); !reflect.DeepEqual(got, last) {
		t.Errorf("opened again, the rows are %+v, want %+v", got, last)
	}
	if rows, err := again.w.AgentsShown(t.Context(), "tidy"); err != nil || len(rows) != 0 {
		t.Errorf("another fleet's agents: %v (%v), want none", rows, err)
	}
}
