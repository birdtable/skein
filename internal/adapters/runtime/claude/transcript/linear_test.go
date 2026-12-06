package transcript

import (
	"bytes"
	"fmt"
	"testing"
)

// linearSizes are the made-up transcripts the linear test reads, in lines:
// 1x, 4x and 16x.
func linearSizes() []int { return []int{2000, 8000, 32000} }

// linearBound is how far past its share of the 1x transcript's cost the
// 16x one may run: 16x the lines within 18x the allocations and the bytes.
const linearBound = 18.0 / 16.0

// linesOf is a made-up transcript of n lines, held in memory: the shapes
// bench's writeTranscript streams to a file (tool calls, every third left
// without its result, a reply with usage, a send to a peer and its result,
// a prompt now and then), each with ids of its own, over a minute each
// hundred lines.
func linesOf(n int) []byte {
	var b bytes.Buffer
	lines := 0
	put := func(format string, a ...any) {
		fmt.Fprintf(&b, format+"\n", a...)
		lines++
	}
	for i := 0; lines < n; i++ {
		ts := fmt.Sprintf("2026-10-21T%02d:%02d:00Z", 12+i/6000%12, i/100%60)
		switch {
		case i%50 == 0:
			put(`{"type":"user","timestamp":"%s","promptId":"p%d","message":{"role":"user","content":"carry on with ticket %d and say when the gate is green"}}`, ts, i, i)
		case i%17 == 0:
			put(`{"type":"assistant","timestamp":"%s","message":{"id":"m%d","model":"claude-opus-5-5","usage":{"input_tokens":12,"output_tokens":340,"cache_read_input_tokens":90000},"content":[{"type":"tool_use","id":"u%d","name":"SendMessage","input":{"to":"lead","message":"PR %d is up, gate green","summary":"PR up"}}]}}`, ts, i, i, i)
			put(`{"type":"user","timestamp":"%s","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"u%d","content":"ok"}]},"toolUseResult":{"success":true,"msg_id":"id-%d"}}`, ts, i, i)
		default:
			put(`{"type":"assistant","timestamp":"%s","message":{"id":"m%d","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":120,"cache_read_input_tokens":80000},"content":[{"type":"tool_use","id":"u%d","name":"Bash","input":{"command":"go test ./internal/... -run TestThing%d","description":"run the gate"}}]}}`, ts, i, i, i)
			if i%3 != 0 {
				put(`{"type":"user","timestamp":"%s","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"u%d","content":"ok  \tgithub.com/acme/shop/internal/thing\t0.412s"}]}}`, ts, i)
			}
		}
	}
	return b.Bytes()
}

// parseWhole reads src as one transcript, start to end, as the cache reads
// a file it has not seen.
func parseWhole(tb testing.TB, src []byte) *File {
	tb.Helper()
	p := NewParser("linear.jsonl")
	if err := p.Feed(bytes.NewReader(src)); err != nil {
		tb.Fatal(err)
	}
	return p.File()
}

// The parser's cost grows with the transcript, not with its square: a
// transcript of 16 times the lines takes no more than 18 times the
// allocations and the bytes allocated of the 1x one, the 4x one in
// proportion too. Counted, not timed, so a loaded machine moves nothing.
//
// What it costs when this fails: a long-running agent's transcript, read
// whole by the view and the report, takes time and memory that grow with
// its square, and the first call of the day stalls on one session.
func TestTheTranscriptParserIsLinearInItsSize(t *testing.T) {
	t.Parallel()
	type cost struct{ allocs, bytes float64 }
	sizes := linearSizes()
	costs := make([]cost, len(sizes))
	for i, n := range sizes {
		src := linesOf(n)
		if f := parseWhole(t, src); f.Lines < n {
			t.Fatalf("%d lines: the parser read %d", n, f.Lines)
		}
		r := testing.Benchmark(func(b *testing.B) { //nolint:thelper // the body testing.Benchmark times, not a helper
			b.ReportAllocs()
			for b.Loop() {
				parseWhole(b, src)
			}
		})
		costs[i] = cost{float64(r.AllocsPerOp()), float64(r.AllocedBytesPerOp())}
		t.Logf("%6d lines: %8.0f allocs, %10.0f bytes", n, costs[i].allocs, costs[i].bytes)
	}
	base := costs[0]
	for i, n := range sizes[1:] {
		x := float64(n) / float64(sizes[0])
		c := costs[i+1]
		if c.allocs > base.allocs*x*linearBound || c.bytes > base.bytes*x*linearBound {
			t.Errorf("%d lines (%gx): %.1fx the allocations and %.1fx the bytes of %d lines, past %.0fx",
				n, x, c.allocs/base.allocs, c.bytes/base.bytes, sizes[0], x*linearBound)
		}
	}
}

// BenchmarkTranscriptParser is the linear test's three sizes, timed, for a
// quiet machine: ns/op should grow as the lines do. Nothing asserts on it.
func BenchmarkTranscriptParser(b *testing.B) {
	for _, n := range linearSizes() {
		src := linesOf(n)
		b.Run(fmt.Sprintf("lines=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(src)))
			for b.Loop() {
				parseWhole(b, src)
			}
		})
	}
}
