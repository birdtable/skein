package hook

import (
	"testing"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/machine"
)

// machine.toml's hold_awake: "while-working" asks the session start to hold
// the Mac awake for the session's process, recorded on the start's
// event. Unset, or with no pid to hold for, nothing is held.
//
// What it costs when this fails: a Mac set to sleep when idle sleeps in the
// middle of a fleet's run and drops every Remote Control session on it, or
// one set to stay awake never sleeps.
func TestSessionStartHoldsTheMacAwakeWhenAsked(t *testing.T) {
	for _, tc := range []struct {
		name, hold string
		pid        int
		want       []int
	}{
		{"unset", "", 4242, nil},
		{"off", machine.AwakeOff, 4242, nil},
		{"while working", machine.AwakeWorking, 4242, []int{4242}},
		{"no pid", machine.AwakeWorking, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newFixture(t, "builder-2", "building")
			load := x.d.Load
			x.d.Load = func(name string) (*Project, error) {
				p, err := load(name)
				if err == nil {
					p.Tree.Machine.HoldAwake = tc.hold
				}
				return p, err
			}
			var held []int
			x.d.Awake = func(pid int) string { held = append(held, pid); return proc.AwakeHeld }
			x.d.Env.PID = tc.pid
			if code := x.run("SessionStart", "", `{"session_id":"s1","source":"startup"}`); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if len(held) != len(tc.want) || (len(held) == 1 && held[0] != tc.want[0]) {
				t.Fatalf("held for %v, want %v", held, tc.want)
			}
			if got, want := x.events[0].Str("awake"), map[bool]string{true: proc.AwakeHeld, false: ""}[len(tc.want) == 1]; got != want {
				t.Errorf("the start's event says awake %q, want %q", got, want)
			}
		})
	}
}
