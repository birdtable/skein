package engine

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// upDoor is a socket that answers err to "are you up".
type upDoor struct {
	spec.EngineDoor
	err error
}

func (d upDoor) Up(context.Context) error { return d.err }

// traces is what an engine left: last up at at, a log, and a panic file
// that holds something, or one that could not be read.
type traces struct {
	at       time.Time
	log      []string
	panics   string
	panicErr error
	stop     *spec.EngineStop
}

func (t traces) LogTail(int) ([]string, error) { return t.log, nil }
func (traces) Restarting(time.Time) bool       { return false }

func (t traces) LastStop() (spec.EngineStop, bool, error) {
	if t.stop == nil {
		return spec.EngineStop{}, false, nil
	}
	return *t.stop, true, nil
}
func (t traces) Panics() (string, error) { return t.panics, t.panicErr }

// Each way of stopping reads as its own line, from what the service manager
// says of the unit, or, of an end that is a restart's, from the Engine's own
// record, since the manager reads it as any stop; one that answers, or has no unit, has nothing said.
//
// What it costs when this fails: a person reads that they stopped an Engine
// that crashed or ran out of memory, and starts it into the same end.
func TestDown(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 1, 5, 0, 0, time.UTC)
	const last = "last up: not read, the Engine is down"
	down := upDoor{err: spec.ErrEngineDown}
	job := func(p spec.Phase, reason string) svc {
		return svc{units: []string{"dev.skein.engine"}, jobs: map[string]spec.ServiceJob{"dev.skein.engine": {Installed: true, Phase: p, Reason: reason}}}
	}
	was := traces{at: at, log: []string{"stopped"}}
	asked, restart := was, was
	asked.stop, restart.stop = &spec.EngineStop{Reason: spec.EngineStopCommand}, &spec.EngineStop{Reason: spec.EngineStopCommand, Restart: true}
	for name, c := range map[string]struct {
		door   upDoor
		svc    svc
		traces traces
		want   []string
	}{
		"stopped":          {down, job(spec.PhaseStopped, ""), was, []string{last, "how it stopped: stopped by you", "log: stopped"}},
		"by a command":     {down, job(spec.PhaseStopped, ""), asked, []string{last, "how it stopped: stopped by you", "log: stopped"}},
		"by a restart":     {down, job(spec.PhaseStopped, ""), restart, []string{last, "how it stopped: stopped by a restart, and not up again", "log: stopped"}},
		"out of memory":    {down, job(spec.PhaseFailed, "oom-kill"), was, []string{last, "how it stopped: out of memory", "log: stopped"}},
		"killed by jetsam": {down, job(spec.PhaseFailed, "OS_REASON_JETSAM"), was, []string{last, "how it stopped: out of memory", "log: stopped"}},
		"crashed":          {down, job(spec.PhaseFailed, "exit-code"), was, []string{last, "how it stopped: crashed", "log: stopped"}},
		"the host is mute": {down, job(spec.PhaseUnknown, ""), was, []string{last, "log: stopped"}},
		"it answers":       {upDoor{}, job(spec.PhaseRunning, ""), was, nil},
		"no unit":          {down, svc{}, was, nil},
	} {
		got, said := Down(t.Context(), c.door, c.svc, c.traces)
		if said != (c.want != nil) || said && !slices.Equal(got.Lines(), c.want) {
			t.Errorf("%s: %v %q, want %q", name, said, got.Lines(), c.want)
		}
	}
}
