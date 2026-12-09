package hooks

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
)

// ticking is a clock that moves on by step each time it is read.
func ticking(step time.Duration) func() time.Time {
	t := time.Date(2026, 11, 3, 2, 0, 0, 0, time.UTC)
	return func() time.Time { t = t.Add(step); return t }
}

// P-C: an event from a hook that printed 412 bytes carries
// bytes_out 412 and its wall time, whatever its payload was; one that
// printed nothing carries 0; a measure the hook could not take, or a clock
// that went back, leaves the fields off, never 0 (R9). The event's own data
// stays, and the caller's map is never written.
//
// What it costs when this fails: the engine's cost line counts what skein
// read in as what it put into the agent's context, or says a hook cost
// nothing when it was never measured.
func TestEdgeMeasuresItself(t *testing.T) {
	payload := []byte(`{"hook_event_name":"SessionStart","session_id":"0f1e2d3c"}` + strings.Repeat(" ", 300))
	var out bytes.Buffer
	brief := strings.Repeat("b", 412)
	m := Measured(ticking(7*time.Millisecond), payload, &out, func(in []byte, w io.Writer) {
		if len(in) != len(payload) {
			t.Errorf("the hook read %d bytes, want its payload's %d", len(in), len(payload))
		}
		_, _ = io.WriteString(w, brief[:400])
		_, _ = io.WriteString(w, brief[400:])
	})
	if out.String() != brief {
		t.Errorf("the agent got %d bytes, want the hook's 412", out.Len())
	}
	data := map[string]any{"source": "startup"}
	e := m.On(event.Event{Kind: "session.start", Data: data})
	if e.Data[KeyBytesOut] != int64(412) || e.Data[KeyDuration] != (7*time.Millisecond).Nanoseconds() || e.Data["source"] != "startup" {
		t.Errorf("a hook that printed 412 bytes: %v", e.Data)
	}
	if len(data) != 1 {
		t.Errorf("the caller's data was written: %v", data)
	}

	quiet := Measured(ticking(time.Microsecond), payload, io.Discard, func([]byte, io.Writer) {})
	e = quiet.On(event.Event{Kind: "tool.pre"})
	if e.Data[KeyBytesOut] != int64(0) {
		t.Errorf("a hook that printed nothing: %v", e.Data)
	}
	if e.Data[KeyDuration] != time.Microsecond.Nanoseconds() {
		t.Errorf("a quiet hook's wall time: %v", e.Data)
	}

	for name, m := range map[string]Measure{
		"not taken": {},
		"no clock":  Measured(nil, payload, io.Discard, func([]byte, io.Writer) {}),
		"backwards": Measured(ticking(-time.Second), payload, io.Discard, func([]byte, io.Writer) {}),
	} {
		e := m.On(event.Event{Kind: "tool.pre"})
		if _, ok := e.Data[KeyDuration]; ok {
			t.Errorf("%s: a wall time it could not take: %v", name, e.Data)
		}
		if _, ok := e.Data[KeyBytesOut]; ok != (name != "not taken") {
			t.Errorf("%s: bytes: %v", name, e.Data)
		}
	}
}

// measureShare is the most the measure may add to a hook's start: the
// record hook has 2 seconds in all (internal/hook's timeoutRecord), and the
// measure's part of it is two clock reads and a counted writer.
const measureShare = 20 * time.Millisecond

// The hook's start-time gate holds with the measure added: measuring a hook
// that does nothing waits on nothing, so its run ends under measureShare
// after it starts. It runs in a synctest bubble, where time.Now and every
// sleep or timer are the bubble's clock, not the machine's: what it weighs is the measure's waiting, and the same run on any
// box gives the same answer.
//
// What it costs when this fails: every hook of every agent starts later by
// what the measure waits for, and the record hook nears its timeout.
func TestStartTimeGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now() // the bubble's clock
		m := Measured(time.Now, []byte(`{}`), io.Discard, func([]byte, io.Writer) {})
		end := time.Now()
		if took := end.Sub(start); took >= measureShare || !m.Timed || m.Took >= measureShare {
			t.Errorf("the measure adds %v (it says %v) to a hook that does nothing, want under %v", took, m.Took, measureShare)
		}
	})
}
