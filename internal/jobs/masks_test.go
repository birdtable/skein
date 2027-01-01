package jobs

import (
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/redact"
)

// waiting is a queue n wait in, each with a command of its own.
func waiting(n int) []Queue {
	var q Queue
	for i := range n {
		q.Status.Waiting = append(q.Status.Waiting, Holder{
			Slot: -1, PID: 100 + i,
			Command: fmt.Sprintf("go test -run TestNumber%d -count 10 ./internal/jobs ./internal/kernel/spec ./cmd/skein-engine", i),
		})
	}
	return []Queue{q}
}

// counted is a Masks that says how many commands it masked since the last ask.
func counted() (*Masks, func() int) {
	n := 0
	m := &Masks{Mask: func(s string) string {
		n++
		return redact.Shapes().String(s)
	}}
	return m, func() int {
		was := n
		n = 0
		return was
	}
}

// A command is masked once for as long as its slot file holds it: one that
// joins 40 waiters is the one command masked.
//
// What it costs when this fails: the Engine masks every queued command again
// at each look, and its cost grows with the square of the queue.
func TestAJoinedQueueHasOneCommandMasked(t *testing.T) {
	t.Parallel()
	m, masked := counted()
	m.Look(waiting(40))
	if n := masked(); n != 40 {
		t.Fatalf("the first look masked %d commands, want 40", n)
	}
	m.Look(waiting(41))
	if n := masked(); n != 1 {
		t.Errorf("a look after one joined masked %d commands, want 1", n)
	}
}

// A slot file whose command changed under the same name is masked again, and
// what is kept goes with its file.
//
// What it costs when this fails: a row says a command the slot no longer
// runs, or the Engine holds a text for every job it ever saw.
func TestAChangedCommandIsMaskedAgainAndAGoneOneIsForgotten(t *testing.T) {
	t.Parallel()
	m, masked := counted()
	m.Look(waiting(3))
	masked()
	qs := waiting(3)
	qs[0].Status.Waiting[1].Command = "deploy --token=" + "hunter2hunter2"
	m.Look(qs)
	if n := masked(); n != 1 {
		t.Errorf("a look after one command changed masked %d commands, want 1", n)
	}
	if got := qs[0].Status.Waiting[1].Command; strings.Contains(got, "hunter2") || !strings.HasPrefix(got, "deploy --token=") {
		t.Errorf("the changed command is shown as %q, want its token masked", got)
	}
	m.Look(waiting(1))
	if len(m.kept) != 1 {
		t.Errorf("%d commands are kept over a queue that holds 1", len(m.kept))
	}
}

// One look's masking of a queue 40 wait in: every command again, as a
// listing masks, and by what the look before kept.
func BenchmarkMaskingAQueueFortyWaitIn(b *testing.B) {
	b.Run("again", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			MaskQueues(waiting(40))
		}
	})
	b.Run("kept", func(b *testing.B) {
		m := &Masks{}
		m.Look(waiting(40))
		b.ReportAllocs()
		for b.Loop() {
			m.Look(waiting(40))
		}
	})
}
