package capture

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
)

// The sizes are a real fleet's, counted and rounded, no content read: a median of 2.3 MB and a 90th
// percentile of 12 MB a file, about 16 KB of lines round each tool call, four calls a minute.
const (
	medianBytes = 2.3e6
	sigma       = 1.29
	mostBytes   = 90e6
)

func words(r *rand.Rand, n int) string {
	const from = "the gate reads each row of its table and says which one moved since the last run so a person sees what to mend "
	at := r.IntN(len(from))
	s := strings.Repeat(from, n/len(from)+2)
	return s[at : at+n]
}

// near is a length whose median is mid and whose 90th percentile is about high.
func near(r *rand.Rand, mid, high float64) int {
	return int(min(mid*math.Exp(r.NormFloat64()*math.Log(high/mid)/1.28), 40*mid))
}

type made struct {
	w    *bufio.Writer
	n    int64
	r    *rand.Rand
	sess string
	at   time.Time
	call int
}

func (m *made) line(v map[string]any) {
	v["sessionId"], v["timestamp"] = m.sess, m.at.Format(time.RFC3339Nano)
	v["cwd"], v["version"], v["gitBranch"] = "acme/agents/builder-2", "2.1.400", "builder-2/orders"
	b, _ := json.Marshal(v)
	k, _ := m.w.Write(append(b, '\n'))
	m.n += int64(k)
}

// turn is one reply with its tool call and the lines Claude writes round it.
func (m *made) turn(lead bool) {
	m.call++
	r, id := m.r, fmt.Sprintf("%s-%d", m.sess[:8], m.call)
	m.at = m.at.Add(time.Duration(2+r.IntN(26)) * time.Second)
	usage := map[string]any{"input_tokens": 3, "output_tokens": 200 + r.IntN(900), "cache_read_input_tokens": 80000 + m.call*40, "cache_creation_input_tokens": 900, "service_tier": "standard"}
	say := func(block map[string]any) {
		m.line(map[string]any{"type": "assistant", "requestedModel": "claude-opus-5-5", "message": map[string]any{"id": "msg_" + id, "role": "assistant", "model": "claude-opus-5-5", "content": []any{block}, "usage": usage}})
	}
	if m.call%12 == 1 {
		m.line(map[string]any{"type": "user", "promptId": "p" + id, "permissionMode": "default", "message": map[string]any{"role": "user", "content": words(r, near(r, 550, 2000))}})
	}
	say(map[string]any{"type": "thinking", "thinking": "", "signature": words(r, near(r, 2200, 7000))})
	if r.IntN(3) == 0 {
		say(map[string]any{"type": "text", "text": words(r, near(r, 160, 1000))})
	}
	name, in := "Bash", map[string]any{"command": "go test ./internal/orders -run " + words(r, near(r, 286, 1054)), "description": words(r, 50)}
	if r.IntN(5) < 2 { // a script: a short first line and many more, as a heredoc is written
		in["command"] = "cd acme && cat > notes.txt <<'E'\n" + strings.ReplaceAll(words(r, near(r, 600, 3000)), "which ", "which\n") + "\nE"
	}
	switch {
	case lead && r.IntN(9) == 0:
		name, in = "SendMessage", map[string]any{"to": "builder-3", "summary": words(r, 60), "message": words(r, near(r, 607, 1156))}
	case r.IntN(12) == 0:
		name, in = "Edit", map[string]any{"file_path": "acme/agents/builder-2/internal/orders/orders.go", "old_string": words(r, near(r, 300, 2000)), "new_string": words(r, near(r, 400, 3000))}
	}
	say(map[string]any{"type": "tool_use", "id": "toolu_" + id, "name": name, "input": in})
	m.line(map[string]any{"type": "api-request", "body": words(r, 1600)})
	m.at = m.at.Add(time.Duration(r.IntN(4000)) * time.Millisecond)
	out := words(r, near(r, 1000, 7000))
	m.line(map[string]any{"type": "user", "toolUseResult": map[string]any{"stdout": out}, "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_" + id, "content": out}}}})
	if r.IntN(3) < 2 {
		m.line(map[string]any{"type": "attachment", "attachment": map[string]any{"type": "hook_success", "content": words(r, near(r, 2500, 16000))}})
	}
	if lead && r.IntN(5) == 0 {
		body := words(r, near(r, 607, 1156))
		m.line(map[string]any{"type": "user", "promptId": "q" + id, "origin": map[string]any{"kind": "peer", "name": "builder-3", "msg_id": "m" + id, "body": body}, "message": map[string]any{"role": "user", "content": body}})
	}
}

// grow appends turns to p until it gained size bytes.
func grow(t *testing.T, p string, i, round int, size int64) int64 {
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	m := &made{w: bufio.NewWriterSize(f, 1<<20), r: rand.New(rand.NewPCG(uint64(i), uint64(round))), sess: fmt.Sprintf("%08x-0000-4000-8000-%012x", i, i),
		at: time.Date(2026, 12, 9+round, i%24, 0, 0, 0, time.UTC), call: round * 1e6}
	for m.n < size {
		m.turn(i%10 == 0)
	}
	if err := m.w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return m.n
}

func cpu() (user, gc float64) {
	s := []metrics.Sample{{Name: "/cpu/classes/user:cpu-seconds"}, {Name: "/cpu/classes/gc/total:cpu-seconds"}}
	runtime.GC()
	metrics.Read(s)
	return s[0].Value.Float64(), s[1].Value.Float64()
}

func live() float64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapAlloc) / (1 << 20)
}

func TestHeapProbe(t *testing.T) {
	set := strings.Split(os.Getenv("SKEIN_BENCH"), ",") // files, folder, profile: the one variable TestMain keeps
	if len(set) != 4 {
		t.Skip("SKEIN_BENCH is not files,folder,profile,megabytes beside it")
	}
	files, _ := strconv.Atoi(set[0])
	rounds, dir, out := 6, set[1], set[2]
	var paths []string
	var total, longest int64
	at := time.Now()
	for i := range files {
		p := filepath.Join(dir, fmt.Sprintf("%08x-0000-4000-8000-%012x.jsonl", i, i))
		q := (float64(i) + .5) / float64(files) // the size at each quantile, so the sum is the same on every run
		n := grow(t, p, i, 0, int64(min(medianBytes*math.Exp(sigma*math.Sqrt2*math.Erfinv(2*q-1)), mostBytes)))
		total, longest = total+n, max(longest, n)
		if i%13 != 0 { // all but the 31 that go on were last written two days ago
			if err := os.Chtimes(p, at.AddDate(0, 0, -2), at.AddDate(0, 0, -2)); err != nil {
				t.Fatal(err)
			}
		}
		paths = append(paths, p)
	}
	t.Logf("made %d files, %d MB, the longest %d MB, in %s", files, total>>20, longest>>20, time.Since(at).Round(time.Second))
	runtime.MemProfileRate = 16 << 10
	rows := &lastHeld{}
	f := New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: transcript.Reader{}, Machine: "box", After: time.Hour,
		Bound: func() time.Duration { return time.Hour }, Now: time.Now, FullEvery: time.Nanosecond})
	agents := []Agent{{Name: "builder-2", Folders: []string{dir}, Live: paths[0]}}
	mb, _ := strconv.Atoi(set[3])
	beside := make([]byte, mb<<20) // what else the program holds: the collector runs by the whole heap's size
	empty := live()
	for round := range rounds + 1 {
		if round > 0 { // one in thirteen goes on, as 30 live sessions of 400
			for i := 0; i < files; i += 13 {
				grow(t, paths[i], i, round, 60<<10)
			}
		}
		user, gc := cpu()
		var was, is runtime.MemStats
		runtime.ReadMemStats(&was)
		at := time.Now()
		if said := f.Round(t.Context(), agents); len(said) > 0 {
			t.Fatal(said)
		}
		took := time.Since(at)
		runtime.ReadMemStats(&is)
		u, g := cpu()
		t.Logf("round %d: %.1f MB live above an empty feed, CPU %.3f s of its own and %.3f s of the collector (%d runs), %s", round, live()-empty, u-user, g-gc, is.NumGC-was.NumGC, took.Round(time.Millisecond))
	}
	state := 0
	for _, n := range rows.last {
		state += len(n.State)
	}
	t.Logf("of it the made-up record's own checkpoints: %.1f MB", float64(state)/(1<<20))
	if out != "" {
		h, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := pprof.Lookup("heap").WriteTo(h, 0); err != nil {
			t.Fatal(err)
		}
		_ = h.Close()
	}
	runtime.KeepAlive(f)
	runtime.KeepAlive(beside)
}
