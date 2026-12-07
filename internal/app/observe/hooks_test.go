package observe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The hook events are read from the index once it holds the
// spool to its end, each session's last state-setting event with whether
// a tool call came after it, and a live record of that session takes its
// state from it. A line the index has not read makes the hook events
// unread, never a reading of the line before it, and a spool removed takes
// its events with it. The kinds the rule reads are the spool's own.
//
// What it costs when this fails: status shows an agent waiting on a person
// the person already answered, or an index that is behind decides a state.
func TestALiveSessionsStateIsItsLastHookEventOnceTheIndexHoldsTheSpool(t *testing.T) {
	if !slices.Equal(state.HookKinds, []string{spool.SessionStart, spool.SessionEnd, spool.TurnStart, spool.TurnEnd, spool.TurnError, spool.Attention}) ||
		!slices.Equal(state.HookAfter, []string{spool.ToolBefore, spool.ToolAfter, spool.ToolFailed}) {
		t.Fatalf("the rule reads %q and %q, not the spool's kinds", state.HookKinds, state.HookAfter)
	}
	ctx := context.Background()
	day := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	x, err := index.Open(ctx, t.TempDir(), index.Options{Now: func() time.Time { return day.Add(time.Hour) }})
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "2026-10-21.jsonl")
	n := 0
	add := func(kind string, data map[string]any) {
		t.Helper()
		n++
		appendEvent(t, path, spool.Event{V: spool.Version, ID: string(rune('a' + n)), TS: day.Add(time.Duration(n) * time.Second), Project: "acme",
			Agent: "builder-2", Session: "s1", Kind: kind, Src: "hook", Data: data})
	}
	hx := indexOf(x)
	since := day.Add(-24 * time.Hour)
	rd := spec.SessionRead{Path: "1.json", Source: spec.SourceList, Record: spec.Session{PID: 1, SessionID: "s1", Status: spec.StatusBusy}}
	stateOf := func(hooks map[string]*state.HookReading) state.Derived {
		a := Agent{Records: []spec.SessionRead{rd}, Alive: spec.Yes, Hook: HookOf(hooks, []spec.SessionRead{rd})}
		return Derive(a, Project{}, nil, Drift{}).Derived
	}

	add(spool.SessionStart, nil)
	add(spool.TurnStart, nil)
	add(spool.Attention, map[string]any{"why": "permission"})
	hooks, err := Hooks(ctx, hx, []string{dir}, since, []string{"s1", "s2"})
	if err != nil || len(hooks) != 1 {
		t.Fatalf("hooks: %v %v", hooks, err)
	}
	if got := stateOf(hooks); got != (state.Derived{State: contract.WaitingOnYou, Note: "permission prompt", Source: state.SourceHook}) {
		t.Errorf("a permission asked: %+v", got)
	}
	add(spool.ToolAfter, nil)
	hooks, err = Hooks(ctx, hx, []string{dir}, since, []string{"s1"})
	if got := stateOf(hooks); err != nil || got != (state.Derived{State: contract.Working, Source: state.SourceHook}) {
		t.Errorf("the wait answered: %+v %v", got, err)
	}
	add(spool.TurnEnd, nil)
	behind := hx
	behind.Feed = nil
	if hooks, err := Hooks(ctx, behind, []string{dir}, since, []string{"s1"}); !errors.Is(err, ErrHooksBehind) || hooks != nil {
		t.Errorf("a line the index has not read: %v %v", hooks, err)
	}
	if got := stateOf(nil); got != (state.Derived{State: contract.Working, Source: spec.SourceList}) {
		t.Errorf("no hook events read: %+v", got)
	}
	hooks, err = Hooks(ctx, hx, []string{dir}, since, []string{"s1"})
	if got := stateOf(hooks); err != nil || got != (state.Derived{State: contract.Idle, Source: state.SourceHook}) {
		t.Errorf("the turn ended: %+v %v", got, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	hooks, err = Hooks(ctx, hx, []string{dir}, since, []string{"s1"})
	if got := stateOf(hooks); err != nil || got != (state.Derived{State: contract.Working, Source: spec.SourceList}) {
		t.Errorf("the spool removed, its events still in the index: %+v %v", got, err)
	}
	if _, err := Hooks(ctx, HookIndex{}, []string{dir}, since, []string{"s1"}); err == nil {
		t.Error("no index read the hook events")
	}
}

// appendEvent writes e as the spool's next line in path.
func appendEvent(t *testing.T, path string, e spool.Event) {
	t.Helper()
	b, err := spool.Encode(e)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own folder
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
}

// indexOf is x as Hooks reads it, feeding each spool folder before.
func indexOf(x *index.Index) HookIndex {
	fd := x.Feeder()
	latest := func(ctx context.Context, sessions, kinds, after []string) (map[string]*state.HookReading, error) {
		ls, err := x.Read().Latest(ctx, index.LatestQuery{Sessions: sessions, Kinds: kinds, After: after})
		out := map[string]*state.HookReading{}
		for s, l := range ls {
			out[s] = &state.HookReading{Session: s, Kind: l.Kind, Detail: l.Detail, At: l.At, ToolAfter: l.After}
		}
		return out, err
	}
	return HookIndex{Held: fd, Latest: latest, Feed: func(ctx context.Context, dirs []string, since time.Time) error {
		for _, d := range dirs {
			if err := spool.Feed(ctx, fd, d, since); err != nil {
				return err
			}
		}
		_, err := fd.Flush(ctx, index.Budget{})
		return err
	}}
}
