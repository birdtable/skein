package transcript

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// joined is what the index holds after a's read and then b's, read on from
// a's checkpoint: each kind of fact a's then b's, and an action b tells
// again, the call a left open that b's output ended, in a's place.
func joined(a, b Rollout) Rollout {
	out := Rollout{Native: append(append([]Native(nil), a.Native...), b.Native...), End: b.End, next: b.next}
	of, af, bf := reflect.ValueOf(&out.Facts).Elem(), reflect.ValueOf(a.Facts), reflect.ValueOf(b.Facts)
	for i := range of.NumField() {
		if of.Field(i).Kind() == reflect.Slice {
			of.Field(i).Set(reflect.AppendSlice(reflect.AppendSlice(of.Field(i), af.Field(i)), bf.Field(i)))
		}
	}
	acts := append([]fact.Action(nil), a.Facts.Actions...)
	for _, x := range b.Facts.Actions {
		told := false
		for i := range acts {
			if acts[i].ID == x.ID && acts[i].Offset == x.Offset {
				acts[i], told = x, true
			}
		}
		if !told {
			acts = append(acts, x)
		}
	}
	out.Facts.Actions = acts
	return out
}

// resumedAt is src read to n, checkpointed, and read on by Resume over the
// whole of src, with the offset the checkpoint gave.
func resumedAt(t testing.TB, src []byte, n int) (first, rest Rollout, at int64) {
	t.Helper()
	first, err := Read(bytes.NewReader(src[:n]))
	if err != nil {
		t.Fatal(err)
	}
	state, at, err := first.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	rest, err = Resume(bytes.NewReader(src), state)
	if err != nil {
		t.Fatal(err)
	}
	return first, rest, at
}

// A read resumed from a checkpoint reads on and says what one read of the
// whole rollout says, wherever the first read stopped: at the end of each
// of the fixture's lines, one byte into each and half way through each.
// A line the first read did not have whole, its last, is held back: the
// checkpoint is at its start, so the read resumed there reads it once,
// whole, and nothing of it is counted twice or torn. The stops are a count
// of the fixture's lines, never a clock, so the test is the same on a
// loaded machine and under race.
//
// What it costs when this fails: the index's feeder, picking up a rollout
// a live Codex session is still writing, counts a call or a tool call
// twice, drops one, or reads a half-written line as a malformed one.
func TestResume(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var starts []int // each line's first byte
	for i := range src {
		if i == 0 || src[i-1] == '\n' {
			starts = append(starts, i)
		}
	}
	// 19 whole lines and a last with no newline, as the fixture is written
	if len(starts) != 20 || src[len(src)-1] == '\n' {
		t.Fatalf("the fixture has %d lines, its last ending %q; want 20, the last with no newline", len(starts), src[len(src)-1])
	}
	whole, err := Read(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	carried := 0
	for k, s := range starts {
		end := len(src)
		if k+1 < len(starts) {
			end = starts[k+1]
		}
		for _, n := range []int{s, s + 1, (s + end) / 2, end} {
			first, rest, at := resumedAt(t, src, n)
			held := s // the start of the line n is in, or n where it is a line's end
			if n == end && src[end-1] == '\n' {
				held = end
			}
			if at != int64(held) {
				t.Fatalf("stopped at %d, inside line %d at %d: the checkpoint is at %d, want %d, the line's start",
					n, k+1, s, at, held)
			}
			if c := len(first.next.Open); c > 0 {
				carried += c
			}
			if got := joined(first, rest); !reflect.DeepEqual(got, whole) {
				t.Fatalf("stopped at %d of %d bytes, line %d:\n got %+v\nwant %+v", n, len(src), k+1, got, whole)
			}
		}
	}
	if carried == 0 {
		t.Error("no stop fell between a tool call and its output: no open call was carried")
	}
}

// A checkpoint of another version, or one that does not decode, or one no
// reader wrote, is not resumed from: the file is read again from its
// start. The one of another version is a real one, its version changed, so
// the version is what refuses it.
//
// What it costs when this fails: a checkpoint an older skein left, or one
// torn on disk, puts the feeder part way through a line or a call.
func TestACheckpointOfAnotherVersionIsNotResumed(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Read(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := r.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Resume(bytes.NewReader(src), state); err != nil {
		t.Fatalf("this version's checkpoint did not resume: %v", err)
	}
	this := fmt.Sprintf(`"Version":%d`, CheckpointVersion)
	if !bytes.Contains(state, []byte(this)) {
		t.Fatalf("the checkpoint does not carry %s: %.80s", this, state)
	}
	refused := [][]byte{
		[]byte("not a checkpoint"),
		bytes.Replace(state, []byte(this), []byte(fmt.Sprintf(`"Version":%d`, CheckpointVersion+1)), 1),
		[]byte(fmt.Sprintf(`{"Version":%d,"End":-1}`, CheckpointVersion)),
		[]byte(fmt.Sprintf(`{"Version":%d,"End":10,"C":{"Open":[{"ID":"a","Offset":10}]}}`, CheckpointVersion)),
		[]byte(fmt.Sprintf(`{"Version":%d,"End":10,"C":{"Open":[{"ID":"a","Offset":1},{"ID":"a","Offset":2}]}}`, CheckpointVersion)),
	}
	for _, s := range refused {
		if _, err := Resume(bytes.NewReader(src), s); err == nil {
			t.Errorf("resumed from %s", s)
		}
	}
}
