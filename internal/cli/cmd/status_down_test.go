package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type engineLeft struct {
	stop   *spec.EngineStop
	at     time.Time
	panics string
	back   func() bool
}

func (engineLeft) LogTail(int) ([]string, error) { return []string{"skein-engine: stopped"}, nil }
func (l engineLeft) LastStop() (spec.EngineStop, bool, error) {
	if l.stop == nil {
		return spec.EngineStop{}, false, nil
	}
	return *l.stop, true, nil
}
func (l engineLeft) Restarting(time.Time) bool { return l.back != nil && l.back() }

func (l engineLeft) Panics() (string, error) { return l.panics, nil }

func (f *fakeEngineUnit) Units() ([]string, error) { return []string{f.EngineLabel()}, nil }

// With the Engine down, status ends with when it was last up, how it
// stopped, the end of its log and the line that starts it, and starts
// nothing; with it up, or down with nothing that needs it, status says none
// of this.
//
// What it costs when this fails: a person whose Engine ran out of memory
// reads a status that says nothing of it.
func TestStatusSaysTheEngineIsDown(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and EngineTraces
	swap(t, &loginServiceHere, true)
	door, unit := &fakeDoor{}, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseFailed, Reason: "oom-kill"}}
	engineHere(t, door, unit)
	at := time.Date(2026, 12, 7, 1, 5, 0, 0, time.UTC)
	swap(t, &EngineTraces, func(string) spec.EngineTraces { return engineLeft{at: at} })
	d := paths.Dirs{State: isolate.TempDir(t)}
	said, _ := capture(t, func() int { return endStatus(t.Context(), d, true, "", "") })
	want := []string{"the Engine is down: every agent's tool call is refused", "last up: not read, the Engine is down", "how it stopped: out of memory", "log: skein-engine: stopped", "Start it: skein engine start"}
	rest := said
	for _, w := range want {
		_, after, found := strings.Cut(rest, w)
		if !found {
			t.Fatalf("no %q in order in:\n%s", w, said)
		}
		rest = after
	}
	if unit.starts != 0 {
		t.Errorf("status started the Engine %d times", unit.starts)
	}
	if said, _ := capture(t, func() int { return endStatus(t.Context(), d, false, "", "") }); said != "" {
		t.Errorf("with nothing that needs the Engine: %q", said)
	}
	door.upAt = 1
	if said, _ := capture(t, func() int { return endStatus(t.Context(), d, true, "", "") }); said != "" {
		t.Errorf("with the Engine up: %q", said)
	}
}
