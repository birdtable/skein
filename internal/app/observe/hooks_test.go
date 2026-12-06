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

// An agent's state at a past moment is its last hook event by then,
// across its sessions, read once the index holds the spool to its end. A
// moment before the first the index holds is BeforeHeld, and an index
// behind the spool is ErrHooksBehind, never a reading of the lines before.
//
// What it costs when this fails: the past snapshot shows a state from
// after the moment asked about, or guesses one the index never held.
func TestAPastMomentsStateIsItsAgentsLastHookEventBefore(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	x, err := index.Open(ctx, t.TempDir(), index.Options{Now: func() time.Time { return day.Add(time.Hour) }})
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "2026-10-21.jsonl")
	for i, e := range []struct{ agent, session, kind, why string }{
		{"builder-2", "s1", spool.TurnStart, ""},
		{"builder-2", "s1", spool.Attention, "question"},
		{"hub", "h1", spool.SessionStart, ""},
		{"builder-2", "s1", spool.ToolAfter, ""},
		{"builder-2", "s1", spool.SessionEnd, ""},
	} {
		ev := spool.Event{V: spool.Version, ID: string(rune('a' + i)), TS: day.Add(time.Duration(i+1) * time.Minute), Project: "acme",
			Agent: e.agent, Session: e.session, Kind: e.kind, Src: "hook"}
		if e.why != "" {
			ev.Data = map[string]any{"why": e.why}
		}
		appendEvent(t, path, ev)
	}
	hx := indexOf(x)
	from := day.Add(-24 * time.Hour)
	at := func(mins int) map[string]state.Derived {
		t.Helper()
		hooks, err := HooksAt(ctx, hx, []string{dir}, AtQuery{Project: "acme", Agents: []string{"builder-2", "hub"}, From: from, At: day.Add(time.Duration(mins)*time.Minute + time.Second)})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]state.Derived{}
		for a, h := range hooks {
			out[a], _ = state.Past(h)
		}
		return out
	}
	if got := at(2); got["builder-2"] != (state.Derived{State: contract.WaitingOnYou, Note: "question", Source: state.SourceHook}) || len(got) != 1 {
		t.Errorf("at 2 minutes, a question asked: %+v", got)
	}
	if got := at(4); got["builder-2"] != (state.Derived{State: contract.Working, Source: state.SourceHook}) || got["hub"].State != contract.Idle {
		t.Errorf("at 4 minutes, the question answered: %+v", got)
	}
	if got := at(5); got["builder-2"].State != contract.Exited {
		t.Errorf("at 5 minutes, the session ended: %+v", got)
	}
	_, err = HooksAt(ctx, hx, []string{dir}, AtQuery{Project: "acme", Agents: []string{"hub"}, From: from, At: from.Add(-time.Minute)})
	if b := (BeforeHeld{}); !errors.As(err, &b) || !b.From.Equal(from) {
		t.Errorf("a moment before the index holds: %v", err)
	}
	appendEvent(t, path, spool.Event{V: spool.Version, ID: "z", TS: day.Add(10 * time.Minute), Project: "acme", Agent: "hub", Session: "h1", Kind: spool.TurnStart, Src: "hook"})
	behind := hx
	behind.Feed = nil
	if _, err := HooksAt(ctx, behind, []string{dir}, AtQuery{Project: "acme", Agents: []string{"hub"}, From: from, At: day.Add(3 * time.Minute)}); !errors.Is(err, ErrHooksBehind) {
		t.Errorf("a line the index has not read: %v", err)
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
	latestAt := func(ctx context.Context, q AtQuery, kinds, after []string) (map[string]*state.HookReading, error) {
		ls, err := x.Read().LatestAt(ctx, index.LatestAtQuery{Project: q.Project, Agents: q.Agents, Kinds: kinds, After: after, From: q.From, At: q.At})
		out := map[string]*state.HookReading{}
		for a, l := range ls {
			out[a] = &state.HookReading{Session: l.Session, Kind: l.Kind, Detail: l.Detail, At: l.At, ToolAfter: l.After}
		}
		return out, err
	}
	return HookIndex{Held: fd, Latest: latest, LatestAt: latestAt, Feed: func(ctx context.Context, dirs []string, since time.Time) error {
		for _, d := range dirs {
			if err := spool.Feed(ctx, fd, d, since); err != nil {
				return err
			}
		}
		_, err := fd.Flush(ctx, index.Budget{})
		return err
	}}
}
