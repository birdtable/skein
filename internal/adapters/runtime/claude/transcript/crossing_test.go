package transcript

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An agent whose context has stood over its warning's floor for more of its
// transcript than a read back holds (MaxTail) keeps one crossing date while
// the file grows: the reply where the climb crossed the floor, the same
// round after round. The Engine keys the warning to its lead by that date
// (watch.Agent.ContextPast), so the date is the warning's episode. It reads
// as skein-engine's door does, through a reader that keeps its memo
// between rounds (Rises).
//
// What it costs when this fails: the date is the oldest reply the bounded
// read reached, which moves forward with every reply the agent writes, so
// each round is a new episode and the agent and its lead are told again
// every round, all night.
func TestACrossingPastTheReadBoundStaysPutAsTheFileGrows(t *testing.T) {
	t.Parallel()
	const limit, share = 200_000, 80 // a floor of 160,000
	home := isolate.TempDir(t)
	dir := "/work/builder-2"
	folder := Dir(home, dir)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "s-1.jsonl")
	start := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	// every reply over the floor from the first, with no compaction
	end := writeOverFloor(t, path, start, 0, MaxTail+MaxTail/16, 170_000)
	q := spec.ContextAsk{Agent: "builder-2", Dir: dir, Session: "s-1", Limit: limit, Share: share, Window: 30 * time.Minute}
	rd := Reader{Rises: &Rises{}}

	first := rd.ContextOf([]string{home}, q, end)
	if first.Rise == nil || first.Rise.Since.IsZero() {
		t.Fatalf("a context over its floor has no crossing date: %+v", first)
	}
	if !first.Rise.Since.Equal(start) {
		t.Errorf("the climb crossed the floor at the file's first reply, %s; the read says %s, %s later",
			start.Format(time.RFC3339), first.Rise.Since.Format(time.RFC3339), first.Rise.Since.Sub(start))
	}

	// a round later the agent has written a few more replies
	next := writeOverFloor(t, path, end.Add(time.Second), 1, 64<<10, 171_000)
	second := rd.ContextOf([]string{home}, q, next)
	if second.Rise == nil || !second.Rise.Since.Equal(first.Rise.Since) {
		var got time.Time
		if second.Rise != nil {
			got = second.Rise.Since
		}
		t.Errorf("one climb moved its crossing date from %s to %s as the file grew 64 KB: the lead is told again",
			first.Rise.Since.Format(time.RFC3339), got.Format(time.RFC3339))
	}
}

// writeOverFloor appends to path at least bytes of replies, one a second
// from at, each holding ctx tokens, and is the last reply's time; from
// numbers their message ids apart from an earlier call's.
func writeOverFloor(t *testing.T, path string, at time.Time, from, bytes int, ctx int64) time.Time {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	last := at
	for i, n := 0, 0; n < bytes; i++ {
		last = at.Add(time.Duration(i) * time.Second)
		k, err := fmt.Fprintf(w, `{"type":"assistant","timestamp":"%s","message":{"id":"m%d-%d","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":120,"cache_read_input_tokens":%d},"content":[{"type":"tool_use","id":"u%d-%d","name":"Bash","input":{"command":"go test ./internal/thing","description":"run the gate"}}]}}`+"\n",
			last.Format(time.RFC3339Nano), from, i, ctx-3, from, i)
		if err != nil {
			t.Fatal(err)
		}
		n += k
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return last
}
