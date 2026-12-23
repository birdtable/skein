package hook

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// machine.toml's hold_awake: "while-working" asks the session start to hold
// the machine awake for the session's process, recorded on the start's
// event. Unset, or with no pid to hold for, nothing is held. A /clear or a
// compaction keeps the process, and the hold its start made, so it says kept
// and makes no second one; a resume is a process of its own, and holds.
//
// What it costs when this fails: a machine set to sleep when idle sleeps in
// the middle of a fleet's run and drops every Remote Control session on it,
// one set to stay awake never sleeps, or each /clear adds a hold.
func TestSessionStartHoldsTheMachineAwakeWhenAsked(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, tc := range []struct {
		name, hold, source string
		pid                int
		want               []int
		says               string
	}{
		{"unset", "", "startup", 4242, nil, ""},
		{"off", roster.AwakeOff, "startup", 4242, nil, ""},
		{"while working", roster.AwakeWorking, "startup", 4242, []int{4242}, spec.AwakeHeld},
		{"a resume", roster.AwakeWorking, "resume", 4242, []int{4242}, spec.AwakeHeld},
		{"a clear", roster.AwakeWorking, "clear", 4242, nil, spec.AwakeKept},
		{"a compaction", roster.AwakeWorking, "compact", 4242, nil, spec.AwakeKept},
		{"no pid", roster.AwakeWorking, "startup", 0, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newFixture(t, "builder-2", "building")
			load := x.d.Load
			x.d.Load = func(name string) (*Project, error) {
				p, err := load(name)
				if err == nil {
					m := roster.MachineOf(p.Tree.Machine)
					m.HoldAwake = tc.hold
					p.Tree.Machine = &m
				}
				return p, err
			}
			var held []int
			x.d.Awake = func(pid int) string { held = append(held, pid); return spec.AwakeHeld }
			x.d.Env.PID = tc.pid
			if code := x.run("SessionStart", "", `{"session_id":"s1","source":"`+tc.source+`"}`); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if len(held) != len(tc.want) || (len(held) == 1 && held[0] != tc.want[0]) {
				t.Fatalf("held for %v, want %v", held, tc.want)
			}
			if got := x.events[0].Str("awake"); got != tc.says {
				t.Errorf("the start's event says awake %q, want %q", got, tc.says)
			}
		})
	}
}
