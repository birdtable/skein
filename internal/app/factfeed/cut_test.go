package factfeed

import (
	"fmt"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
)

// A note over the put's cap is cut at its facts' lines with each fact
// weighed once: what the cut marshals is a few times the note, however many
// parts it makes, and each part is under the cap with every fact in one.
// A count of bytes marshalled holds under the race detector, which makes
// a count of bytes allocated meaningless.
//
// What it costs when this fails: a first read of a large transcript halves
// its note again and again and marshals every fact once a level, a hundred
// times the file's size allocated, and a worker's collector takes its cores.
func TestACutWeighsEachFactOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's marshal to count it
	at := time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
	var facts transcriptfact.Facts
	const lines = 4000
	for i := range lines {
		facts.Calls = append(facts.Calls, transcriptfact.Call{ID: fmt.Sprintf("m%d", i), Session: "s1", Seq: int64(i), At: at.Add(time.Duration(i) * time.Second),
			Model: "claude-opus-5-5", Offset: int64(i + 1)})
	}
	n := &note{id: transcriptfact.FileID{Dev: 1, Ino: 2}, path: "/x/s1.jsonl", from: 0, to: lines + 1, state: []byte(`{"v":1}`), facts: facts}
	whole := weight(noteOf(n))
	capBytes := whole / 50

	var marshalled int64
	plain := marshal
	t.Cleanup(func() { marshal = plain })
	marshal = func(v any) ([]byte, error) {
		b, err := plain(v)
		marshalled += int64(len(b))
		return b, err
	}
	parts := cutToFit(n, capBytes)
	marshal = plain

	if marshalled > 4*whole {
		t.Errorf("cutting a note of %d KB into %d parts marshalled %d KB, %.1f times the note; want 4 at most", whole>>10, len(parts), marshalled>>10, float64(marshalled)/float64(whole))
	}
	calls := 0
	for i, p := range parts {
		if w := weight(p); w > capBytes {
			t.Errorf("part %d weighs %d, over the cap %d", i, w, capBytes)
		}
		if (p.State != nil) != (i == len(parts)-1) {
			t.Errorf("part %d of %d has state %q: only the last carries it", i, len(parts), p.State)
		}
		calls += len(p.Facts.Calls)
	}
	if calls != lines || len(parts) < 50 {
		t.Errorf("%d parts carry %d calls, want at least 50 parts and all %d", len(parts), calls, lines)
	}
}
