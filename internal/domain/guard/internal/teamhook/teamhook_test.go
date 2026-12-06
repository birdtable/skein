package teamhook

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// #1840: a closed hook that times out denies and an open one allows with
// unread; output over the token budget is cut for an open hook and denies
// for a closed one; over the time budget, a closed hook denies and an open
// one allows with unread.
//
// What it costs when this fails: a hook the team closed waves a call
// through when it hangs, or an open hook's hang holds every call it guards.
func TestATeamHookIsClosedOrOpen(t *testing.T) {
	t.Parallel()
	ev := spec.Event{Kind: "PreToolUse"}
	argv := []string{"bin/scope"}
	for _, c := range []struct {
		name string
		hook Hook
		run  hookrunner.Result
		hold bool
		want Verdict
		says string
	}{
		{name: "closed timeout", hook: Hook{Name: "scope", Timeout: 20 * time.Millisecond}, hold: true,
			want: Verdict{}, says: "timed out"},
		{name: "open timeout", hook: Hook{Name: "scope", Open: true, Timeout: 20 * time.Millisecond}, hold: true,
			want: Verdict{Allow: true, Unread: true}, says: "timed out"},
		{name: "closed allows", hook: Hook{Name: "scope"}, run: hookrunner.Result{Exit: 0},
			want: Verdict{Allow: true}},
		{name: "open denies", hook: Hook{Name: "scope", Open: true}, run: hookrunner.Result{Exit: 2, Stdout: []byte("no pushes to main\n")},
			want: Verdict{}, says: "hook scope: no pushes to main"},
		{name: "closed exit 1", hook: Hook{Name: "scope"}, run: hookrunner.Result{Exit: 1},
			want: Verdict{}, says: "exited 1"},
		{name: "open exit 1", hook: Hook{Name: "scope", Open: true}, run: hookrunner.Result{Exit: 1},
			want: Verdict{Allow: true, Unread: true}, says: "exited 1"},
		{name: "closed over tokens", hook: Hook{Name: "scope", Budget: Budget{Tokens: 2}}, run: hookrunner.Result{Exit: 0, Stdout: []byte("123456789012")},
			want: Verdict{}, says: "3 tokens, over its budget of 2"},
		{name: "open over tokens", hook: Hook{Name: "scope", Open: true, Budget: Budget{Tokens: 2}}, run: hookrunner.Result{Exit: 2, Stdout: []byte("1234567890123")},
			want: Verdict{Cut: true}, says: "hook scope: 12345678"},
		{name: "closed over ms", hook: Hook{Name: "scope", Budget: Budget{Ms: 100}}, run: hookrunner.Result{Exit: 0, Elapsed: 150 * time.Millisecond},
			want: Verdict{}, says: "took 150ms, over its budget of 100ms"},
		{name: "open over ms", hook: Hook{Name: "scope", Open: true, Budget: Budget{Ms: 100}}, run: hookrunner.Result{Exit: 0, Elapsed: 150 * time.Millisecond},
			want: Verdict{Allow: true, Unread: true}, says: "over its budget of 100ms"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.hook.Argv = argv
			f := &hookrunner.Fake{Script: map[string]hookrunner.Result{c.hook.Name: c.run}, Hold: c.hold}
			got := Run(t.Context(), f, c.hook, ev)
			reason := got.Reason
			got.Reason = ""
			if got != c.want || !strings.Contains(reason, c.says) {
				t.Errorf("%s: %+v %q, want %+v saying %q", c.name, got, reason, c.want, c.says)
			}
		})
	}
}

// #1840: a hook that names no program is a failure by its mode, never an
// allow of a closed hook, and a hook with no timeout is still bounded.
//
// What it costs when this fails: a closed hook with an empty run allows
// everything, or a hook with no timeout holds the call for ever.
func TestAHookWithNoProgramOrTimeout(t *testing.T) {
	t.Parallel()
	if v := Run(t.Context(), &hookrunner.Fake{}, Hook{Name: "empty"}, spec.Event{}); v.Allow || !strings.Contains(v.Reason, "names no program") {
		t.Errorf("a closed hook with no program: %+v", v)
	}
	var r deadlined
	Run(t.Context(), &r, Hook{Name: "slow", Argv: []string{"bin/slow"}, Open: true}, spec.Event{})
	if !r.set {
		t.Errorf("a hook with no timeout ran with no deadline, want DefaultTimeout's")
	}
}

// deadlined is a Runner that records whether it was run under a deadline.
type deadlined struct{ set bool }

func (d *deadlined) Run(ctx context.Context, _ hookrunner.Hook, _ spec.Event) hookrunner.Result {
	_, d.set = ctx.Deadline()
	return hookrunner.Result{}
}
