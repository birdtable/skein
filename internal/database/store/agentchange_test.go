//go:build cgo

package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/agentmarks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ranAt is builder-1's row, running in session since at.
func ranAt(session string, at time.Time) spec.AgentState {
	return spec.AgentState{Project: "acme", Agent: "builder-1", Machine: "box", State: spec.AgentRunning,
		Session: session, Launcher: "tmux", Since: at, Seen: at}
}

// Two rows of one agent worked out over the same row and written side by
// side: one is kept, and the other is told the row in its way and leaves
// nothing, the event that made it neither.
//
// What it costs when this fails: a park written beside a start is lost, and
// the agent holds its place under the cap while it is parked.
func TestOfTwoChangesOverOneRowOneWinsAndTheOtherIsToldTheRow(t *testing.T) {
	t.Parallel()
	w, ctx := fleetWriter(t), t.Context()
	var over *spec.AgentState
	for round := range 20 {
		at := at0(t).Add(time.Duration(round) * time.Minute)
		names := [2]string{"a" + at.Format("1504"), "b" + at.Format("1504")}
		var errs [2]error
		var wg sync.WaitGroup
		for i, name := range names {
			wg.Go(func() {
				e := spec.SpoolEvent{ID: "e-" + name, TS: at, Project: "acme", Agent: "builder-1", Session: name, Kind: spec.SpoolSessionStart, Src: spec.SrcHook}
				errs[i] = w.ChangeAgent(ctx, spec.AgentChange{State: spec.AgentStateChange{To: ranAt(name, at), Over: over}, Event: &e})
			})
		}
		wg.Wait()
		won := 0
		if errs[0] != nil {
			won = 1
		}
		if errs[won] != nil {
			t.Fatalf("round %d: neither row was kept: %v, %v", round, errs[0], errs[1])
		}
		var way *spec.AgentStateInTheWay
		if !errors.As(errs[1-won], &way) || way.Held == nil || way.Held.Session != names[won] {
			t.Fatalf("round %d: the other was told %v, want the row of %s in its way", round, errs[1-won], names[won])
		}
		if got := states(t, w, "acme"); len(got) != 1 || got[0].Session != names[won] {
			t.Fatalf("round %d: the row is %+v, want %s's", round, got, names[won])
		}
		if n := eventRows(t, w, "e-"+names[1-won]); n != 0 {
			t.Fatalf("round %d: the refused change left %d rows of its event", round, n)
		}
		over = way.Held
	}
}

// A row another writer changed after this one read it is worked out again
// over the row there: an end, a park's line and a start each keep what they
// bring and move the row that is held, once.
//
// What it costs when this fails: an agent's end is refused and lost, or
// written over a start the Engine did not know of.
func TestAStateIsWorkedOutAgainOverTheRowThatCameBetween(t *testing.T) {
	t.Parallel()
	at := at0(t)
	later := at.Add(2 * time.Minute)
	for name, c := range map[string]struct {
		tell func(ctx context.Context, w *Writer) error
		want string
	}{
		"its session's process ended": {want: spec.AgentStopped, tell: func(ctx context.Context, w *Writer) error {
			return w.EndSession(ctx, "acme", "builder-1", "s2", later)
		}},
		"a hook's session end": {want: spec.AgentStopped, tell: func(ctx context.Context, w *Writer) error {
			return w.PutEvent(ctx, spec.SpoolEvent{ID: "end", TS: later, Project: "acme", Agent: "builder-1", Session: "s2",
				Kind: spec.SpoolSessionEnd, Src: spec.SrcHook}, nil)
		}},
		"a park's line": {want: spec.AgentParked, tell: func(ctx context.Context, w *Writer) error {
			return w.RecordLine(ctx, "acme", []byte(`{"project":"acme","machine":"box","agent":"builder-1","action":"parked","at":"`+later.Format(time.RFC3339)+`"}`))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, ctx := fleetWriter(t), t.Context()
			first, between := ranAt("s1", at), ranAt("s2", at.Add(time.Minute))
			if err := w.PutAgentState(ctx, first); err != nil {
				t.Fatal(err)
			}
			if err := w.ChangeAgent(ctx, spec.AgentChange{State: spec.AgentStateChange{To: between, Over: &first}}); err != nil {
				t.Fatal(err)
			}
			if err := c.tell(ctx, w); err != nil {
				t.Fatal(err)
			}
			if got := states(t, w, "acme"); len(got) != 1 || got[0].State != c.want || !got[0].Since.Equal(later) {
				t.Errorf("the row is %+v, want %s since %s", got, c.want, later)
			}
		})
	}
}

// A write that did not commit leaves the agent's marks as they were and lets
// its next write go on, and so does one whose caller stopped waiting.
//
// What it costs when this fails: an agent reads as parked by a line the
// record never took, or every later write of it waits for good.
func TestAWriteThatFailedLeavesTheAgentAsItWas(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	if err := w.PutAgentState(ctx, ranAt("s1", at)); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	end := []agentMove{{project: "acme", agent: "builder-1", mark: agentmarks.Exit("s1", at.Add(time.Minute))}}
	if err := w.changing(ctx, end, func(_ []spec.AgentStateChange, told func(error)) error {
		told(refused)
		return refused
	}); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	gone, stop := context.WithCancel(ctx)
	stop()
	if err := w.EndSession(gone, "acme", "builder-1", "s1", at.Add(time.Minute)); !errors.Is(err, context.Canceled) {
		t.Fatalf("an end whose caller is gone: %v", err)
	}
	if err := w.SeeAgent(ctx, "acme", "box", "builder-1", at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := w.PutAgentState(ctx, ranAt("s1", at)); err != nil { // held already: moves nothing
		t.Fatal(err)
	}
	if got := states(t, w, "acme"); len(got) != 1 || got[0].State != spec.AgentRunning || !got[0].Seen.Equal(at.Add(2*time.Minute)) {
		t.Errorf("the row is %+v, want it running, seen at %s", got, at.Add(2*time.Minute))
	}
}

// Writes of many events that move the same agents, side by side and in
// opposite orders, all end.
//
// What it costs when this fails: two histories written at once wait on each
// other for good.
func TestWritesOfManyAgentsDoNotWaitOnEachOther(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	start := func(agent, id string) spec.EventPut {
		return spec.EventPut{Event: spec.SpoolEvent{ID: id + agent, TS: at, Project: "acme", Agent: agent, Session: "s-" + agent, Kind: spec.SpoolSessionStart, Src: spec.SrcHook}}
	}
	var wg sync.WaitGroup
	for i := range 20 {
		id := at.Add(time.Duration(i) * time.Second).Format("150405")
		puts := []spec.EventPut{start("builder-1", id), start("builder-2", id)}
		if i%2 == 1 {
			puts[0], puts[1] = puts[1], puts[0]
		}
		wg.Go(func() {
			if err := w.PutEvents(ctx, puts); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// A change that brings both an event and a line, or no whole row, is refused
// before the transaction.
func TestAChangeThatIsNotOneIsRefused(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	e := spec.SpoolEvent{ID: "e1", TS: at, Project: "acme", Agent: "builder-1", Kind: spec.SpoolSessionEnd, Src: spec.SrcHook}
	if err := w.ChangeAgent(t.Context(), spec.AgentChange{State: spec.AgentStateChange{To: ranAt("s1", at)}, Event: &e, Line: []byte(`{}`)}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("an event and a line: %v, want spec.ErrRefusedRow", err)
	}
	if err := w.ChangeAgent(t.Context(), spec.AgentChange{}); err == nil {
		t.Error("a change with no row was taken")
	}
}
