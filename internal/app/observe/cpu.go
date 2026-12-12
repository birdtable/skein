package observe

import (
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// CPUWindow is how far back an agent's CPU seconds are summed.
const CPUWindow = 12 * time.Hour

// CPUUsed is the CPU seconds an agent's processes used over Window, as the
// Engine's watch recorded them, and how many of them ran outside a `skein
// job`. Seconds the watch did not see, a process that began and ended between
// two reads, are not in it: it is a floor.
type CPUUsed struct {
	Seconds float64       `json:"seconds"`
	Outside float64       `json:"outside"`
	Window  time.Duration `json:"window"`
}

// MarkCPU sets each agent's CPU seconds over CPUWindow from the sample
// events the Engine's watch recorded. An agent with no sample in the window
// has none shown, never a 0. What it returns is why the events could not be
// read, and then it marks nothing.
func MarkCPU[A any](d paths.Dirs, project string, now time.Time, agents []A, at func(*A) (string, **CPUUsed)) (unread []string) {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return []string{"the CPU seconds: " + err.Error()}
	}
	ev, err := spec.ReadKind(src, project, spec.SpoolSample, now.Add(-CPUWindow), now)
	if err != nil {
		return []string{"the CPU seconds: " + err.Error()}
	}
	if len(ev.Unread) > 0 {
		for _, why := range ev.Unread {
			unread = append(unread, "the CPU seconds: "+why)
		}
		return unread
	}
	for i := range agents {
		name, out := at(&agents[i])
		*out = cpuOf(ev.Of(name))
	}
	return nil
}

// cpuOf is the CPU seconds the sample events say, nil where none carries one.
func cpuOf(events []spec.SpoolEvent) *CPUUsed {
	var u CPUUsed
	seen := false
	for _, e := range events {
		all, ok := e.Data[engine.KeyCPU].(float64)
		if e.Kind != spec.SpoolSample || !ok {
			continue
		}
		seen = true
		u.Seconds += all
		if o, ok := e.Data[engine.KeyCPUOutside].(float64); ok {
			u.Outside += o
		}
	}
	if !seen {
		return nil
	}
	u.Window = CPUWindow
	return &u
}
