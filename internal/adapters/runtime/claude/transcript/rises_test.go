package transcript

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A round reads only what the file gained since the last: the memo goes on
// from where the file's whole lines ended, not from the end back.
//
// What it costs when this fails: each round reads every agent's transcript
// back to where its climb crossed the floor, 7.2 s a round at 50 agents of
// 10 MB each over the floor.
func TestARoundReadsOnlyWhatTheFileGained(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), "s-1.jsonl")
	start := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	end := writeOverFloor(t, path, start, 0, 2<<20, 170_000)
	q := spec.ContextAsk{Limit: 200_000, Share: 80, Window: 30 * time.Minute}
	m := &Rises{}

	first := riseIn([]string{path}, q, end, m)
	read := m.bytesRead()
	if read < 2<<20 {
		t.Fatalf("the first read of a 2 MB climb read %d bytes: it never reached the climb's start", read)
	}
	next := writeOverFloor(t, path, end.Add(time.Second), 1, 64<<10, 171_000)
	second := riseIn([]string{path}, q, next, m)
	if gained := m.bytesRead() - read; gained > 2*TailChunk {
		t.Errorf("a round after the file gained 64 KB read %d bytes: it read back past what was new", gained)
	}
	if first == nil || second == nil || !second.Since.Equal(start) || !first.Since.Equal(start) {
		t.Errorf("the memo lost the crossing: first %+v, second %+v, want since %s", first, second, start)
	}
	if fresh := riseIn([]string{path}, q, next, nil); !reflect.DeepEqual(second, fresh) {
		t.Errorf("the memo's rise %+v is not a fresh read's %+v", second, fresh)
	}
}

// Read through the memo, a rise is the one a fresh read gives, round after
// round: as the context climbs, crosses the floor, is compacted, climbs
// again and falls, with a line half written at a round, with the floor
// changed, with the file written again in place, lines the same lengths,
// and with the file replaced by a shorter one.
//
// What it costs when this fails: the Engine's warnings come from a rise the
// transcript no longer holds: a crossing date from before a compaction, or
// a rate from replies a replaced file never had.
func TestTheMemoAnswersAsAFreshReadDoes(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, "s-1.jsonl")
	at := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	q := spec.ContextAsk{Limit: 200_000, Share: 80, Window: 10 * time.Minute}
	m := &Rises{}
	n := 0
	round := func(what string, q spec.ContextAsk) {
		t.Helper()
		got, want := riseIn([]string{path}, q, at, m), riseIn([]string{path}, q, at, nil)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the memo's rise is %+v, a fresh read's %+v", what, got, want)
		}
	}
	climb := func(from, to int64, step time.Duration) {
		t.Helper()
		for c := from; c <= to; c += (to - from) / 20 {
			at = at.Add(step)
			appendLine(t, path, replyLine(at, n, c)+"\n")
			n++
		}
	}
	climb(20_000, 120_000, time.Minute)
	round("under the floor", q)
	climb(120_000, 190_000, time.Minute)
	round("past the floor", q)
	climb(190_000, 195_000, time.Minute)
	round("over the floor, the climb's start out of the window", q)

	at = at.Add(time.Minute)
	half := replyLine(at, n, 196_000)
	appendLine(t, path, half[:len(half)/2])
	round("with a reply half written", q)
	appendLine(t, path, half[len(half)/2:]+"\n")
	n++
	round("with the reply written whole", q)

	climb(40_000, 170_000, 30*time.Second) // compacted, and over the floor again
	round("after a compaction", q)
	lower := q
	lower.Share = 50
	round("with a lower floor", lower)
	round("with the floor back", q)
	climb(30_000, 60_000, time.Minute) // a compaction under the floor
	round("compacted under the floor", q)
	climb(100_000, 190_000, time.Minute)
	round("over the floor again", q)

	// written again in place, each line the length it was, every context
	// low: the memo's last newline is where it was, and nothing else is
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	low := regexp.MustCompile(`"cache_read_input_tokens":\d+`).ReplaceAllFunc(b, func(m []byte) []byte {
		digits := len(m) - len(`"cache_read_input_tokens":`)
		return []byte(`"cache_read_input_tokens":1` + strings.Repeat("0", digits-1))
	})
	if err := os.WriteFile(path, low, 0o600); err != nil {
		t.Fatal(err)
	}
	round("the file written again in place", q)
	climb(20_000, 30_000, time.Minute)
	round("the file written again in place, and grown", q)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	climb(150_000, 180_000, time.Second)
	round("a new file in its place", q)

	// written again in place with only its first reply changed, under the floor where it stood
	// over it: the bytes before the memo's stop are the ones it read, and its start is not
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	climb(170_000, 190_000, time.Minute)
	round("a climb over the floor from its first reply", q)
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	first := bytes.IndexByte(b, '\n')
	head := regexp.MustCompile(`"cache_read_input_tokens":\d+`).ReplaceAllFunc(b[:first], func(m []byte) []byte {
		digits := len(m) - len(`"cache_read_input_tokens":`)
		return []byte(`"cache_read_input_tokens":1` + strings.Repeat("0", digits-1))
	})
	if err := os.WriteFile(path, append(head, b[first:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	round("the file's first reply written again in place", q)

	if m.held() == 0 {
		t.Error("the memo held no file")
	}
}

// replyLine is a main-thread reply at at holding ctx tokens, numbered n.
func replyLine(at time.Time, n int, ctx int64) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"r%d","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":120,"cache_read_input_tokens":%d},"content":[{"type":"text","text":"ok"}]}}`,
		at.Format(time.RFC3339Nano), n, ctx-3)
}

// appendLine appends s to path as it is, a newline only where s has one.
func appendLine(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
