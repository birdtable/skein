package teamhooks

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// A line is one spool line Run asked for.
type line struct {
	kind string
	data map[string]any
}

// roster is testdata/skein.toml's hooks, read as the edge reads them.
func roster(t *testing.T) []read.Hook {
	t.Helper()
	src, err := os.ReadFile("testdata/skein.toml")
	if err != nil {
		t.Fatal(err)
	}
	hs, finds, err := read.Hooks(read.Project, "skein.toml", src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("the roster's hooks: %v %v", err, finds)
	}
	return hs
}

// ticks is a clock that moves on by step each reading.
func ticks(step time.Duration) func() time.Time {
	at := time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)
	return func() time.Time { at = at.Add(step); return at }
}

// #1841: for a builder on tool.before, the open hook that times out writes
// an unread line and the call goes on, the closed hook that denies stops the
// call with its reason, and the hook after it never runs; the standdown
// hook, on another event, and a hook whose scope leaves the agent out, are
// skipped.
//
// What it costs when this fails: a team's closed hook waves through what it
// denies, an open one's hang stops the call, or a hook runs for an agent its
// scope leaves out.
func TestTeamHooksDenyOrRecordUnread(t *testing.T) {
	t.Parallel()
	f := &hookrunner.Fake{Script: map[string]hookrunner.Result{
		"ticket-scope": {Exit: 2, Stdout: []byte("no ticket names this path\n")},
		"after":        {Exit: 0},
	}}
	slow := holdOne{Fake: f, hold: "lint-scope"}
	var lines []line
	d := Deps{Runner: slow, Record: func(k string, data map[string]any) error { lines = append(lines, line{k, data}); return nil }}
	got := Run(t.Context(), d, roster(t), "tool.before", Who{Agent: "builder-2", Kind: "builder"}, spec.Event{Kind: "PreToolUse"})
	if got != "hook ticket-scope: no ticket names this path" {
		t.Errorf("the call's deny: %q", got)
	}
	var ran []string
	for _, c := range f.Calls() {
		ran = append(ran, c.Hook.Name)
	}
	if want := []string{"lint-scope", "ticket-scope"}; !reflect.DeepEqual(ran, want) {
		t.Errorf("hooks run %v, want %v", ran, want)
	}
	if len(lines) != 2 || lines[0].kind != spool.GuardUnread || lines[0].data[KeyHook] != "lint-scope" ||
		lines[1].kind != spool.GuardDecision || lines[1].data[KeyDecision] != Deny || lines[1].data[KeyHook] != "ticket-scope" {
		t.Errorf("lines %+v, want lint-scope unread then ticket-scope denied", lines)
	}
	f2 := &hookrunner.Fake{Script: map[string]hookrunner.Result{"after": {Exit: 0}}}
	if got := Run(t.Context(), Deps{Runner: f2}, roster(t), "tool.before", Who{Agent: "e2e"}, spec.Event{}); got != "" || len(f2.Calls()) != 1 {
		t.Errorf("an agent no scope names: %q after %v, want only after run", got, f2.Calls())
	}
}

// holdOne is the fake with one hook that hangs until its context ends.
type holdOne struct {
	*hookrunner.Fake
	hold string
}

func (h holdOne) Run(ctx context.Context, hk hookrunner.Hook, e spec.Event) hookrunner.Result {
	if hk.Name != h.hold {
		return h.Fake.Run(ctx, hk, e)
	}
	held := &hookrunner.Fake{Hold: true}
	_ = h.Fake.Run(ctx, hk, e) // recorded as a call; its own answer is not the one returned
	return held.Run(ctx, hk, e)
}

// #1841: a team hook's run, from its [[hook]] in the roster to its spool
// line, carries the edge's cost beside its verdict: the bytes it puts
// before the agent and the wall time of the run.
//
// What it costs when this fails: a team's hooks cost the agent's context and
// time that skein_overhead never sees.
func TestTeamHookCostEndToEnd(t *testing.T) {
	t.Parallel()
	f := &hookrunner.Fake{Script: map[string]hookrunner.Result{"ticket-scope": {Exit: 2, Stdout: []byte("no ticket")}}}
	var lines []line
	d := Deps{Runner: f, Now: ticks(3 * time.Millisecond), Record: func(k string, data map[string]any) error { lines = append(lines, line{k, data}); return nil }}
	Run(t.Context(), d, roster(t), "tool.before", Who{Agent: "hub"}, spec.Event{})
	if len(lines) != 1 {
		t.Fatalf("lines %+v, want ticket-scope's alone", lines)
	}
	got := lines[0].data
	if got[KeyHook] != "ticket-scope" || got[hooks.KeyBytesOut] != int64(len("hook ticket-scope: no ticket")) || got[hooks.KeyDuration] != (3*time.Millisecond).Nanoseconds() {
		t.Errorf("the cost row: %v, want ticket-scope's bytes and 3ms", got)
	}
}
