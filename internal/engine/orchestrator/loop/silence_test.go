package loop

import (
	"testing"
	"testing/synctest"
	"time"

	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A working agent with no event for silence_read gets one read, and not
// another until it is heard again; each event that says it works puts the
// read off by the whole length, though no round read it.
//
// What it costs when this fails: a session that hung, or whose stop was
// lost, reads as working for as long as nothing else moves; or a long build
// is read every two minutes.
func TestASilentWorkingAgentIsReadOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, f := running(t)
		s := Silence{Timers: set, After: func() time.Duration { return 2 * time.Minute }}
		s.Read("builder-1", statecontract.Working, time.Now(), time.Now())
		time.Sleep(90 * time.Second)
		s.Heard("builder-1", spec.SpoolToolBefore, time.Now())
		time.Sleep(119 * time.Second)
		f.want(t, "3m29s, an event at 1m30s")
		time.Sleep(time.Second)
		one := "builder-1 silence_read 3m30s"
		f.want(t, "3m30s", one)
		s.Read("builder-1", statecontract.Working, f.start.Add(90*time.Second), time.Now()) // the read finds it working still
		time.Sleep(time.Hour)
		f.want(t, "an hour on, with no event", one)
		s.Heard("builder-1", spec.SpoolToolAfter, time.Now())
		time.Sleep(2 * time.Minute)
		f.want(t, "2m past its next event", one, "builder-1 silence_read 1h5m30s")
	})
}

// A reading that finds the agent not working cancels its read, and an event
// newer than that reading stands against it. An event that says nothing of
// work sets none, and neither does any with silence_read off.
//
// What it costs when this fails: an agent at its prompt is read for its
// silence, or a slow read of one that has just begun a turn drops its timer.
func TestOnlyAWorkingAgentIsReadForItsSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, f := running(t)
		after := 2 * time.Minute
		s := Silence{Timers: set, After: func() time.Duration { return after }}
		s.Heard("builder-1", spec.SpoolToolBefore, time.Now())
		s.Heard("builder-2", spec.SpoolTurnEnd, time.Now())
		s.Heard("builder-3", spec.SpoolTurnStart, time.Now())
		time.Sleep(time.Second)
		s.Read("builder-1", statecontract.Idle, time.Now(), time.Now())
		s.Read("builder-3", statecontract.Idle, f.start.Add(-time.Minute), f.start.Add(-time.Second)) // read before its turn began
		time.Sleep(time.Hour)
		f.want(t, "one idle since, one at its turn's end, one that began a turn", "builder-3 silence_read 2m0s")
		after = 0
		s.Heard("builder-1", spec.SpoolToolBefore, time.Now())
		s.Read("builder-2", statecontract.Working, time.Now(), time.Now())
		time.Sleep(time.Hour)
		f.want(t, "off", "builder-3 silence_read 2m0s")
	})
}

// A read that could not say what the agent does leaves its timer, and
// silence_read turned off takes every agent's, whenever it was to come and
// whether or not the round read it.
//
// What it costs when this fails: one unread list, and an agent that hung is
// not read for its silence; or a read a person turned off is still made.
func TestAnUnreadAgentKeepsItsSilenceTimerAndOffTakesIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, f := running(t)
		after := 2 * time.Minute
		s := Silence{Timers: set, After: func() time.Duration { return after }}
		s.Heard("builder-1", spec.SpoolToolBefore, time.Now())
		s.Read("builder-1", statecontract.Unknown, time.Time{}, time.Now())
		time.Sleep(time.Hour)
		one := "builder-1 silence_read 2m0s"
		f.want(t, "unread", one)
		s.Heard("builder-1", spec.SpoolToolBefore, time.Now())
		s.Heard("builder-2", spec.SpoolToolBefore, time.Now()) // which the next round does not read
		after = 0
		s.Read("builder-1", statecontract.Working, time.Now(), time.Now())
		time.Sleep(time.Hour)
		f.want(t, "off", one)
	})
}
