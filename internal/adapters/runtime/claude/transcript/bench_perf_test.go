//go:build perf

package transcript

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// benchSizes are the synthetic transcripts the bench reads, in MB: the next
// size is one more line.
var benchSizes = []int{40, 120, 400}

// benchFlat is how far the largest file's MB/s may fall below the smallest
// one's: within 20%.
const benchFlat = 0.8

// benchBudget is the whole bench's time, writing the files and parsing them.
const benchBudget = 20 * time.Second

// writeTranscript streams a synthetic transcript of at least mb megabytes to
// a file in dir, a line at a time, so the test holds a line in memory and
// never the file: tool calls, every third left without its result, a reply
// with usage, a send to a peer and its result, and a prompt now and then.
func writeTranscript(t *testing.T, dir string, mb int) string {
	t.Helper()
	path := filepath.Join(dir, fmt.Sprintf("bench-%d.jsonl", mb))
	f, err := os.Create(path) //nolint:gosec // the test's own temp folder
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	want := int64(mb) << 20
	var n int64
	for i := 0; n < want; i++ {
		var k int
		switch {
		case i%50 == 0:
			k, err = fmt.Fprintf(w, `{"type":"user","timestamp":"2026-10-21T12:00:00Z","promptId":"p%d","message":{"role":"user","content":"carry on with ticket %d and say when the gate is green"}}`+"\n", i, i)
		case i%17 == 0:
			k, err = fmt.Fprintf(w, `{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"id":"m%d","model":"claude-opus-5-5","usage":{"input_tokens":12,"output_tokens":340,"cache_read_input_tokens":90000},"content":[{"type":"tool_use","id":"u%d","name":"SendMessage","input":{"to":"lead","message":"PR %d is up, gate green","summary":"PR up"}}]}}`+"\n"+
				`{"type":"user","timestamp":"2026-10-21T12:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"u%d","content":"ok"}]},"toolUseResult":{"success":true,"msg_id":"id-%d"}}`+"\n", i, i, i, i, i)
		default:
			k, err = fmt.Fprintf(w, `{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"id":"m%d","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":120,"cache_read_input_tokens":80000},"content":[{"type":"tool_use","id":"u%d","name":"Bash","input":{"command":"go test ./internal/... -run TestThing%d","description":"run the gate"}}]}}`+"\n", i, i, i)
			if err == nil && i%3 != 0 {
				var r int
				r, err = fmt.Fprintf(w, `{"type":"user","timestamp":"2026-10-21T12:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"u%d","content":"ok  \tgithub.com/acme/shop/internal/thing\t0.412s"}]}}`+"\n", i)
				k += r
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		n += int64(k)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// parseRate is the MB/s at which a parser reads path: bytes over the wall
// time of the parse alone, the file already written. It feeds a chunk at a
// time and stops at deadline, so a parser that slows as the file grows
// gives the rate it had reached, and the bench fails in its budget rather
// than run for minutes; whole is whether it read the file to its end.
func parseRate(t *testing.T, path string, deadline time.Time) (rate float64, whole bool) {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // the test's own temp folder
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // read only
	p := NewParser(path)
	buf := make([]byte, 1<<20)
	var read int64
	start := time.Now()
	for time.Now().Before(deadline) {
		n, err := f.Read(buf)
		if n > 0 {
			if ferr := p.Feed(bytes.NewReader(buf[:n])); ferr != nil {
				t.Fatal(ferr)
			}
			read += int64(n)
		}
		if errors.Is(err, io.EOF) {
			whole = true
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	took := time.Since(start)
	if whole && len(p.File().Steps) != MaxSteps {
		t.Fatalf("%s: %d steps kept, want the window of %d: the synthetic file is not read as a transcript", path, len(p.File().Steps), MaxSteps)
	}
	return float64(read) / (1 << 20) / took.Seconds(), whole
}

// The transcript_bench test: a synthetic transcript of 40, 120 and 400 MB,
// each streamed to a temp file and deleted after, is parsed at an MB/s
// that stays within 20% across the sizes, and the whole of it runs under
// 20 s. It runs only with SKEIN_BENCH=1, a variable of its
// own that no tier sets or forwards: a timing on a shared box is noise, and
// SKEIN_TEST=all, which check-linux and a release set, reds a tree on it
// (26.9 MB/s at 400 MB against a floor of 28 on one Linux machine). A
// default run, and a SKEIN_TEST=all run, skip it by name. It times the parse, unlike the work count of
// TestAToolCallCostsTheSameAtTheEndOfAHugeTranscriptAsAtTheStart, so it
// catches a cost that count does not see.
//
// What it costs when this fails: a 738 MB transcript reads at 3 MB/s by its
// end, and the index falls behind the sessions it reads.
func TestTranscriptBench(t *testing.T) {
	if os.Getenv("SKEIN_BENCH") != "1" || testing.Short() || raceOn {
		t.Skip("TestTranscriptBench writes and reads 560 MB, about 5 s, and times it: it runs only with SKEIN_BENCH=1, never under -short or the race detector. " +
			"Run it on a quiet box with SKEIN_BENCH=1 go test ./internal/adapters/runtime/claude/transcript -run TestTranscriptBench")
	}
	begin := time.Now()
	deadline := begin.Add(benchBudget)
	dir := t.TempDir()
	rates := make([]float64, len(benchSizes))
	for i, mb := range benchSizes {
		path := writeTranscript(t, dir, mb)
		var whole bool
		rates[i], whole = parseRate(t, path, deadline)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		t.Logf("%4d MB: %.1f MB/s", mb, rates[i])
		if !whole {
			t.Errorf("%d MB was not read in the bench's %s: stopped at %.1f MB/s", mb, benchBudget, rates[i])
			rates = rates[:i+1]
			break
		}
	}
	first, last := rates[0], rates[len(rates)-1]
	if last < benchFlat*first {
		t.Errorf("%d MB parsed at %.1f MB/s, below %.0f%% of %d MB's %.1f MB/s: the parse slows as the transcript grows",
			benchSizes[len(benchSizes)-1], last, benchFlat*100, benchSizes[0], first)
	}
	if took := time.Since(begin); took > benchBudget {
		t.Errorf("the bench took %s, over its %s", took.Round(time.Millisecond), benchBudget)
	}
}
