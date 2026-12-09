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
	at     time.Time
	panics string
}

func (l engineLeft) LastUp() (time.Time, error)  { return l.at, nil }
func (engineLeft) LogTail(int) ([]string, error) { return []string{"skein-engine: stopped"}, nil }
func (l engineLeft) Panics() (string, error)     { return l.panics, nil }

func (f *fakeEngineUnit) Units() ([]string, error) { return []string{f.EngineLabel()}, nil }

// With the Engine down, status ends with when it was last up, how it
// stopped, the end of its log and the line that starts it, and starts
// nothing; with it up, status says none of this.
//
// What it costs when this fails: a person whose Engine ran out of memory
// reads a status that says nothing of it.
func TestStatusSaysTheEngineIsDown(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and EngineTraces
	swap(t, &launchdHere, true)
	door, unit := &fakeDoor{}, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseFailed, Reason: "oom-kill"}}
	engineHere(t, door, unit)
	at := time.Date(2026, 12, 7, 1, 5, 0, 0, time.UTC)
	swap(t, &EngineTraces, func(string) spec.EngineTraces { return engineLeft{at: at} })
	d := paths.Dirs{State: isolate.TempDir(t)}
	said, _ := capture(t, func() int { return endStatus(t.Context(), d, "", "") })
	want := []string{"the Engine is down: every agent's tool call is refused", "last up 2026-12-07 01:05Z", "how it stopped: out of memory", "log: skein-engine: stopped", "Start it: skein engine start"}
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
	door.upAt = 1
	if said, _ := capture(t, func() int { return endStatus(t.Context(), d, "", "") }); said != "" {
		t.Errorf("with the Engine up: %q", said)
	}
}
