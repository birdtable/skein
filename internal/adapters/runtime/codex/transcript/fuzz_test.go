package transcript

import (
	"bytes"
	"os"
	"reflect"
	"testing"
)

// FuzzRollout: whatever a rollout holds, torn at its end, retyped or
// hostile, a read stopped anywhere checkpoints at the start of a line,
// and the read resumed from there says what one read of the whole says.
// Each seed ends in a half-written line.
//
// What it costs when this fails: a rollout a newer Codex writes, or one
// cut short by a crash, stops the feeder or is counted another way after a
// restart.
func FuzzRollout(f *testing.F) {
	src, err := os.ReadFile(fixture)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(src, len(src)/2)
	f.Add(src[:len(src)-9], len(src)-30)
	f.Add([]byte("{\n}\n{"), 2)
	f.Add([]byte(`{"type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"shell","arguments":"{}"}}`+"\n"+
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"ok"}}`+"\n"+`{"type":"event_msg"`), 110)
	f.Fuzz(func(t *testing.T, b []byte, at int) {
		whole, err := Read(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if at < 0 {
			at = -at
		}
		at %= len(b) + 1
		first, err := Read(bytes.NewReader(b[:at]))
		if err != nil {
			t.Fatal(err)
		}
		state, off, err := first.Checkpoint()
		if err != nil {
			return // a state over its cap, or a time JSON can't hold: read again from the start
		}
		if off > int64(at) || (off > 0 && b[off-1] != '\n') {
			t.Fatalf("a checkpoint at %d, stopped at %d: not a line's start before the stop", off, at)
		}
		rest, err := Resume(bytes.NewReader(b), state)
		if err != nil {
			t.Fatal(err)
		}
		if got := joined(first, rest); !reflect.DeepEqual(got, whole) {
			t.Fatalf("stopped at %d of %d bytes:\n got %+v\nwant %+v", at, len(b), got, whole)
		}
	})
}
