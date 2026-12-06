package ledger

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// vectorStream is the six vectors as the ledger lines they are: each
// payload with its payload_digest, prev_hash and hash after its own keys.
func vectorStream(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, v := range vectors(t) {
		out = append(out, strings.TrimSuffix(v.Payload, "}")+`,"payload_digest":"`+v.PayloadDigest+`","prev_hash":"`+v.PrevHash+`","hash":"`+v.Hash+`"}`)
	}
	return out
}

func verify(t *testing.T, s string) Report {
	t.Helper()
	r, err := Verify(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Verify holds the six vectors, and names the line and the kind of each
// of seven single changes to them in testdata/broken (a digest, a hash, a
// prev_hash, a seq, a key, a value and a deleted line), each the vectors'
// stream but for one byte or one line. Lines an older skein wrote before
// the chain began are counted, not failed; one after it, a torn last line
// and a line that is not JSON are each a failure.
//
// What it costs when this fails: an edited ledger reads as whole, or a
// whole one reads as edited and nobody trusts the check.
func TestVerify(t *testing.T) {
	t.Parallel()
	good := vectorStream(t)
	whole := strings.Join(good, "\n") + "\n"
	if r := verify(t, whole); r.First != nil || r.Lines != 6 || r.Unchained != 0 || r.Head != vectors(t)[5].Hash {
		t.Fatalf("the vectors: %+v, first %+v", r, r.First)
	}
	old := `{"schema":1,"at":"2026-10-21T12:00:00Z","project":"acme","agent":"hub","action":"started","by":"operator"}` + "\n"
	if r := verify(t, old+old+whole); r.First != nil || r.Lines != 8 || r.Unchained != 2 {
		t.Errorf("two schema 1 lines before the chain: %+v, first %+v", r, r.First)
	}

	for name, want := range map[string]Failure{
		"digest":    {Line: 3, Seq: 3, Kind: DigestKind},
		"hash":      {Line: 3, Seq: 3, Kind: HashKind},
		"prev_hash": {Line: 3, Seq: 3, Kind: PrevHashKind},
		"seq":       {Line: 3, Seq: 5, Kind: SeqGap},
		"key":       {Line: 3, Seq: 3, Kind: DigestKind},
		"value":     {Line: 3, Seq: 3, Kind: DigestKind},
		"deleted":   {Line: 3, Seq: 4, Kind: SeqGap},
	} {
		b, err := os.ReadFile(filepath.Join("testdata", "broken", name+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		if !oneChange(name, string(b), good) {
			t.Errorf("testdata/broken/%s.jsonl is not the vectors' stream with one change on its line 3", name)
		}
		if r := verify(t, string(b)); r.First == nil || *r.First != want || r.Head != vectors(t)[1].Hash {
			t.Errorf("%s: %+v, first %+v; want %+v after the head %s", name, r, r.First, want, vectors(t)[1].Hash)
		}
	}

	for name, c := range map[string]struct {
		s    string
		want Failure
	}{
		"an unchained line after the chain": {whole + old, Failure{Line: 7, Kind: BadLine}},
		"a seq 1 restart after the chain":   {whole + good[0] + "\n", Failure{Line: 7, Seq: 1, Kind: SeqGap}},
		"a torn last line":                  {whole + good[0], Failure{Line: 7, Kind: TornTail}},
		"a line that is not JSON":           {"{\"schema\":2,\n" + whole, Failure{Line: 1, Kind: BadLine}},
		"a name twice":                      {strings.Replace(good[0], `{"action"`, `{"seq":1,"action"`, 1) + "\n", Failure{Line: 1, Kind: BadLine}},
		"a line past MaxLine":               {strings.Repeat("x", MaxLine+10) + "\n" + whole, Failure{Line: 1, Kind: BadLine}},
	} {
		if r := verify(t, c.s); r.First == nil || *r.First != c.want {
			t.Errorf("%s: %+v, first %+v; want %+v", name, r, r.First, c.want)
		}
	}
}

// oneChange is whether broken is good's lines with line 3 deleted, for
// the deleted case, or changed in one byte.
func oneChange(name, broken string, good []string) bool {
	lines := strings.Split(strings.TrimSuffix(broken, "\n"), "\n")
	if name == "deleted" {
		return strings.Join(lines, "\n") == strings.Join(append(good[:2:2], good[3:]...), "\n")
	}
	if len(lines) != len(good) || strings.Join(lines[:2], "") != strings.Join(good[:2], "") || strings.Join(lines[3:], "") != strings.Join(good[3:], "") {
		return false
	}
	a, b, n := lines[2], good[2], 0
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			n++
		}
	}
	return n == 1
}

// A chainReader gives n sealed lines, one at a time as they are read, and
// keeps the most live heap it saw every 20,000 lines.
type chainReader struct {
	t       *testing.T
	n, i    int
	prev    string
	buf     []byte
	maxHeap uint64
}

func (r *chainReader) Read(p []byte) (int, error) {
	for len(r.buf) == 0 {
		if r.i == r.n {
			return 0, io.EOF
		}
		r.i++
		l, err := Seal(r.prev, Line{Schema: Schema, At: time.Date(2026, 11, 2, 9, 0, r.i, 0, time.UTC), Project: "acme", Agent: "builder-2",
			Action: Started, Reason: "declared and not running", By: "hub", Machine: "box", Seq: int64(r.i)})
		if err != nil {
			r.t.Fatal(err)
		}
		b, err := json.Marshal(l)
		if err != nil {
			r.t.Fatal(err)
		}
		r.buf, r.prev = append(b, '\n'), l.Hash
		if r.i%20000 == 0 {
			r.maxHeap = max(r.maxHeap, liveHeap())
		}
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

// liveHeap is the heap's live bytes after a collection.
func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// Verify reads a 200,000-line chain, about 70 MB, with its live heap never
// 8 MiB above where it began: it holds a line at a time, never the stream.
//
// What it costs when this fails: verifying a year's ledger takes the
// machine's memory with it.
func TestVerifyIsStreaming(t *testing.T) { //nolint:paralleltest // serial: it reads the process's heap, which the package's parallel tests would move
	r := &chainReader{t: t, n: 200_000, prev: Genesis}
	base := liveHeap()
	rep, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if rep.First != nil || rep.Lines != r.n || rep.Head != r.prev {
		t.Fatalf("the chain: %+v, first %+v", rep, rep.First)
	}
	grew := int64(r.maxHeap) - int64(base)
	t.Logf("the live heap grew %d bytes over %d lines", grew, r.n)
	if grew > 8<<20 {
		t.Errorf("the live heap grew %d bytes over %d lines, past 8 MiB: Verify holds the stream", grew, r.n)
	}
}
