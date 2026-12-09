package hooks

// A hook measures itself at the edge (P-C, the engine's
// cost): only the hook knows how many bytes it printed to the agent and how
// long it ran. The two are integers on the event the hook
// spools, named as spec.Edge names the same two, and a failure to measure
// leaves them off the event, never 0 (R9, R5).

import (
	"io"
	"maps"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
)

// The data keys a measured event carries: the bytes the hook printed and
// its wall time in nanoseconds, spec.Edge's bytes_out and duration_ns.
const (
	KeyBytesOut = "bytes_out"
	KeyDuration = "duration_ns"
)

// A Measure is one hook run's output and wall time. Its zero value is a
// measure not taken, which stamps nothing.
type Measure struct {
	// Bytes are what the hook wrote to its output, the agent's context.
	Bytes int64
	// Took is the run's wall time on the monotonic clock; Timed is false
	// where it could not be read (no clock, or one that went back).
	Took  time.Duration
	Timed bool
	taken bool
}

// counter passes what is written to w and counts the bytes w took.
type counter struct {
	w io.Writer
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// Measured runs h, a hook, on payload with its output to out, and is what h
// printed and how long it ran by now (time.Now in the binary, whose reading
// carries the monotonic clock). The payload is what came in and is never
// counted. A panic in h is not caught here: the edge's recover is.
func Measured(now func() time.Time, payload []byte, out io.Writer, h func(payload []byte, out io.Writer)) Measure {
	var start time.Time
	if now != nil {
		start = now()
	}
	c := &counter{w: out}
	h(payload, c)
	m := Measure{Bytes: c.n, taken: true}
	if now != nil {
		if d := now().Sub(start); d >= 0 {
			m.Took, m.Timed = d, true
		}
	}
	return m
}

// On is e with m on its data: bytes_out always, duration_ns where it was
// timed. A measure not taken leaves e as it is. e's own data map is copied,
// never written.
func (m Measure) On(e event.Event) event.Event {
	if !m.taken {
		return e
	}
	data := maps.Clone(e.Data)
	if data == nil {
		data = map[string]any{}
	}
	data[KeyBytesOut] = m.Bytes
	if m.Timed {
		data[KeyDuration] = m.Took.Nanoseconds()
	}
	e.Data = data
	return e
}
