package cmd

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// otherRelease is this release's door while an Engine of door speaks
// answers: a read of its fleets is refused, naming that number, until the
// Engine there is stopped, and then the door is a down Engine's.
type otherRelease struct {
	*fakeDoor
	speaks  int
	running *fakeDoor
}

type speaksDoor int

func (speaksDoor) Error() string        { return spec.ErrDoorMismatch.Error() }
func (speaksDoor) Is(target error) bool { return target == spec.ErrDoorMismatch }
func (s speaksDoor) EngineSpeaks() int  { return int(s) }

func (o *otherRelease) Fleets(ctx context.Context) (spec.EngineFleets, error) {
	if o.running.upAt != 0 {
		return spec.EngineFleets{}, speaksDoor(o.speaks)
	}
	return o.fakeDoor.Fleets(ctx)
}

// builds is a last stop's record that gives each build in turn, the last
// one again.
type builds struct {
	engineLeft
	of []string
}

func (b *builds) LastStop() (spec.EngineStop, bool, error) {
	s := spec.EngineStop{Build: b.of[0]}
	if len(b.of) > 1 {
		b.of = b.of[1:]
	}
	return s, true, nil
}

// A person's restart and stop end a running Engine of another release, an
// older one's or a newer one's, in its own door number: a restart then
// starts this release's and says which was ended and which runs; a stop is
// refused while a launcher holds an agent of its fleets, and so are the two
// that pause or stand agents down, each naming engine restart; a dry run
// sends nothing. An Engine from before the first stop is left refused.
//
// What it costs when this fails: an upgrade by our own notes ends on a
// refusal that says to type the line just refused, and every agent's guarded
// tool call is refused from then on.
func TestAStopAndARestartEndAnotherReleasesEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name          string
		speaks        int
		again, held   bool
		dry           bool
		o             EngineStopOptions
		code          int
		stops, starts int
		say           []string
	}{
		{name: "restart, older", speaks: 45, again: true, stops: 1, starts: 1, say: []string{"the Engine is up, v0.6.2 now and v0.5.2 ended"}},
		{name: "restart, newer", speaks: spec.DoorVersion + 1, again: true, held: true, stops: 1, starts: 1, say: []string{"the Engine is up", "the agents are untouched"}},
		{name: "restart, dry", speaks: 45, again: true, dry: true},
		{name: "stop", speaks: 45, stops: 1, say: []string{"the Engine is stopped until", "the one stopped was v0.5.2"}},
		{name: "stop, an agent runs", speaks: 45, held: true, code: ending.Code(ending.Refused), say: []string{"acme's builder", "engine restart"}},
		{name: "stop, pausing first", speaks: 45, o: EngineStopOptions{Park: true}, code: ending.Code(ending.Refused), say: []string{"engine restart"}},
		{name: "stop, agents too", speaks: 45, o: EngineStopOptions{WithAgents: true, Yes: true}, code: ending.Code(ending.Refused), say: []string{"engine restart"}},
		{name: "before the first stop", speaks: firstStopDoor - 1, again: true, code: ending.Code(ending.Failed)},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, parkRoster)
			p.worktree(t, "builder")
			if c.held {
				p.fake.Hold("acme", "builder")
			}
			swap(t, &launchdHere, true) // the unit is the fake's, whatever system this is
			d := envDirs(t)
			if err := os.MkdirAll(d.State, 0o700); err != nil { // the Engine that ran made it
				t.Fatal(err)
			}
			old := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
			here := &otherRelease{fakeDoor: &fakeDoor{}, speaks: c.speaks, running: old}
			unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
			engineHere(t, here.fakeDoor, unit)
			swap(t, &EngineDoor, func(string) spec.EngineDoor { return here })
			swap(t, &OtherEngineDoor, func(_ string, door int) spec.EngineDoor {
				if door != c.speaks {
					t.Errorf("the Engine of door %d is spoken to in %d", c.speaks, door)
				}
				return old
			})
			left := &builds{of: []string{"v0.5.2", "v0.6.2"}}
			swap(t, &EngineTraces, func(string) spec.EngineTraces { return left })
			dryRun(t, c.dry)
			out, code := capture(t, func() int { return engineStop(t.Context(), d, "", c.again, c.o) })
			if code != c.code || len(old.sent) != c.stops || unit.starts != c.starts || p.closes() != 0 {
				t.Errorf("exit %d, %d stops, %d starts, %d closes; want %d, %d, %d and none:\n%s", code, len(old.sent), unit.starts, p.closes(), c.code, c.stops, c.starts, out)
			}
			for _, s := range c.say {
				if !strings.Contains(out, s) {
					t.Errorf("it does not say %q:\n%s", s, out)
				}
			}
		})
	}
}
