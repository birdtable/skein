package transcript

import (
	"bytes"
	"crypto/sha256"
	"encoding"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// fixtures are every transcript the tests hold: this package's and the
// view's.
func fixtures(t *testing.T) [][]byte {
	t.Helper()
	paths, _ := filepath.Glob("../../../../view/read/testdata/claude/projects/*/*.jsonl")
	subs, _ := filepath.Glob("../../../../view/read/testdata/claude/projects/*/*/subagents/*.jsonl")
	var out [][]byte
	for _, p := range append(append([]string{"testdata/hub.jsonl", "testdata/facts.jsonl", "testdata/facts/subagents/agent-a1.jsonl"}, paths...), subs...) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	if len(out) < 5 {
		t.Fatalf("%d fixtures", len(out))
	}
	return out
}

// settled is f with its MCP calls in one order, which a map leaves to
// chance.
func settled(f *File) *File {
	sort.Slice(f.MCP, func(i, j int) bool {
		a, b := f.MCP[i], f.MCP[j]
		if !a.Hour.Equal(b.Hour) {
			return a.Hour.Before(b.Hour)
		}
		return a.Server+"/"+a.Tool < b.Server+"/"+b.Tool
	})
	return f
}

// written is b in a file, by its path.
func written(t *testing.T, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// texted is f with every message's text read, as a route reads one.
func texted(t *testing.T, f *File) *File {
	t.Helper()
	for i, s := range f.Sent {
		var ok bool
		if f.Sent[i].Text, ok = SentText(f, s); !ok {
			t.Fatalf("send %d's text unread", i)
		}
	}
	for i, r := range f.Received {
		var ok bool
		if f.Received[i].Text, ok = ReceivedText(f, r); !ok {
			t.Fatalf("arrival %d's text unread", i)
		}
	}
	return f
}

// resumed is the file at path, b, read to n, checkpointed, and read on
// from the checkpoint's offset by a parser resumed from it and from the
// rows of what was read before it, as the index folds the facts.
func resumed(t *testing.T, path string, b []byte, n int) *File {
	t.Helper()
	p := NewParser(path)
	p.Emit()
	_ = p.Feed(bytes.NewReader(b[:n])) //nolint:errcheck // a bytes.Reader does not fail
	rows := p.Facts()
	state, at, err := p.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if at > int64(n) {
		t.Fatalf("a checkpoint at %d of the %d bytes fed", at, n)
	}
	q, err := Resume(bytes.NewReader(b), path, state, at, fact.Fold(rows, MaxSteps, MaxMessages))
	if err != nil {
		t.Fatal(err)
	}
	_ = q.Feed(bytes.NewReader(b[at:])) //nolint:errcheck // a bytes.Reader does not fail
	return settled(texted(t, q.File()))
}

// cutsOf are the counted offsets a parser stops at in b, whose long line
// is at [longAt, longAt+longLen): the start and the end, the first lines'
// ends and one byte inside the next line, `lines` of each spread over the
// file by count, and the start, the middle and the end of the long one. A
// count of lines and of bytes, never a clock, so the test is the same on a
// loaded machine and under the race detector.
func cutsOf(b []byte, lines, longAt, longLen int) []int {
	var ends []int
	for i, c := range b {
		if c == '\n' {
			ends = append(ends, i+1)
		}
	}
	cuts := []int{0, len(b), longAt, longAt + longLen/2, longAt + longLen - 1, longAt + longLen}
	for k := 0; k < lines && len(ends) > 0; k++ {
		e := ends[k*len(ends)/lines]
		cuts = append(cuts, e, min(e+7, len(b)))
	}
	return cuts
}

// A parser resumed from a checkpoint reads on and
// says what one parser reading the whole file says, wherever the first one
// stopped: between lines, inside one, or inside one past MaxLine. So the
// index can keep a transcript's checkpoint and the next process reads
// only what was written since.
//
// What it costs when this fails: a view started again shows other counts,
// steps or messages than the one before it, from the same files.
//
// The stops are a counted 14 a fixture, not 400 by byte: each is a whole
// resume of the file, and 400 of them took 40 s plain and 20 s under race,
// the same on both.
func TestAParserResumedFromItsCheckpointReadsAsOneThatNeverStopped(t *testing.T) {
	const lines = 4
	long := append([]byte(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"`), bytes.Repeat([]byte("x"), MaxLine+5)...)
	long = append(long, "\"}}\n"...)
	for k, b := range fixtures(t) {
		at := len(b) / 2
		for at > 0 && b[at-1] != '\n' { // the long line goes between two lines
			at--
		}
		b = append(append(append([]byte(nil), b[:at]...), long...), b[at:]...)
		path := written(t, b)
		want := NewParser(path)
		_ = want.Feed(bytes.NewReader(b)) //nolint:errcheck // a bytes.Reader does not fail
		w := settled(want.File())
		for _, n := range cutsOf(b, lines, at, len(long)) {
			if got := resumed(t, path, b, n); !reflect.DeepEqual(got, w) {
				t.Fatalf("fixture %d resumed at %d of %d:\n got %+v\nwant %+v", k, n, len(b), got, w)
			}
		}
	}
}

// A checkpoint of another version, or one that does not decode, is not
// resumed from: the file is read again from its start. The checkpoint of
// another version is a real one, its version changed, so the version is
// what refuses it.
func TestACheckpointOfAnotherVersionIsNotResumed(t *testing.T) {
	if _, err := Resume(bytes.NewReader(nil), "x", []byte("not a checkpoint"), 0, fact.Past{}); err == nil {
		t.Error("a torn checkpoint resumed")
	}
	b, err := os.ReadFile("testdata/hub.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	p := NewParser("x")
	_ = p.Feed(bytes.NewReader(b)) //nolint:errcheck // a bytes.Reader does not fail
	state, at, err := p.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Resume(bytes.NewReader(b), "x", state, at, fact.Past{}); err != nil {
		t.Fatalf("this version's checkpoint did not resume: %v", err)
	}
	this := fmt.Sprintf(`"Version":%d`, CheckpointVersion)
	if !bytes.Contains(state, []byte(this)) {
		t.Fatalf("the checkpoint does not carry %s: %.80s", this, state)
	}
	for _, v := range []int{CheckpointVersion - 1, CheckpointVersion + 1} {
		other := bytes.Replace(state, []byte(this), []byte(fmt.Sprintf(`"Version":%d`, v)), 1)
		if _, err := Resume(bytes.NewReader(b), "x", other, at, fact.Past{}); err == nil {
			t.Errorf("a checkpoint of version %d resumed under version %d", v, CheckpointVersion)
		}
	}
}

// A checkpoint holds no message text, sent, received
// or the last reply's, and what it keeps of a tool's input is redacted.
// The texts are read from the transcript again when asked for, so a
// resumed parser still says them; a line that no longer gives one leaves
// it unread, and one that no longer gives the last reply is not resumed.
//
// What it costs when this fails: the index, a file nobody reads, holds
// every message the fleet sent, and a token pasted into one.
func TestACheckpointHoldsNoMessageTextAndNoSecret(t *testing.T) {
	secret := "AKIA" + strings.Repeat("Q", 16) // built here, so no scanner finds a key in the source
	b := []byte(`{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"id":"a","model":"claude-opus-5-5","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"SendMessage","input":{"to":"builder-2","summary":"key ` + secret + `","message":"the plan for tomorrow"}},{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"aws --key ` + secret + ` s3 ls"}},{"type":"text","text":"the last word"}]}}` + "\n" +
		`{"type":"user","timestamp":"2026-10-21T12:01:00Z","origin":{"kind":"peer","name":"hub","body":"a note from the hub","msg_id":"m1"},"message":{"role":"user","content":"x"}}` + "\n")
	path := written(t, b)
	p := NewParser(path)
	p.Emit()
	_ = p.Feed(bytes.NewReader(b)) //nolint:errcheck // a bytes.Reader does not fail
	rows := fact.Fold(p.Facts(), MaxSteps, MaxMessages)
	state, at, err := p.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"the plan for tomorrow", "a note from the hub", "the last word", secret} {
		if bytes.Contains(state, []byte(s)) {
			t.Errorf("the checkpoint holds %q: %s", s, state)
		}
	}
	q, err := Resume(bytes.NewReader(b), path, state, at, rows)
	if err != nil {
		t.Fatal(err)
	}
	f := q.File()
	if f.Sent[0].Text != "" || f.Received[0].Text != "" {
		t.Errorf("a resumed parser holds its texts: %+v %+v", f.Sent, f.Received)
	}
	if s, _ := SentText(f, f.Sent[0]); s != "the plan for tomorrow" || f.LastText != "the last word" {
		t.Errorf("resumed without its texts: sent %q, last %q", s, f.LastText)
	}
	if r, _ := ReceivedText(f, f.Received[0]); r != "a note from the hub" {
		t.Errorf("resumed without its arrival's text: %q", r)
	}
	if err := os.WriteFile(path, bytes.Replace(b, []byte("a note from the hub"), []byte("a note from the bus"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if r, ok := ReceivedText(f, f.Received[0]); ok {
		t.Errorf("a line that no longer holds its message read as %q", r)
	}
	changed := bytes.Replace(b, []byte("the last word"), []byte("the last ward"), 1)
	if _, err := Resume(bytes.NewReader(changed), path, state, at, rows); err == nil {
		t.Error("resumed over a line that no longer holds its last reply")
	}
}

// A session past both windows, more sends than
// MaxMessages and more steps than MaxSteps, still checkpoints under
// fact.StateMax, and so does one of unanswered calls, long ids and peer
// messages (continuationUnderItsCap), so the index
// keeps its checkpoint and the next process reads on from it. Before,
// the checkpoint held the File's windows, which for a long session is over
// the cap: it was dropped, and every process parsed the file from its
// start (4.6 s for a 704 MB one). The session is a counted MaxMessages+100
// turns, each a send and a shell call with their results.
//
// What it costs when this fails: each view started again parses the
// fleet's largest transcripts whole before its first answer.
func TestASessionPastItsCapsStillCheckpointsUnderStateMax(t *testing.T) {
	var b bytes.Buffer
	turns := MaxMessages + 100
	for i := range turns {
		at := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute)
		fmt.Fprintf(&b, `{"sessionId":"s1","type":"user","timestamp":%q,"message":{"role":"user","content":"go on"}}`+"\n", at.Format(time.RFC3339))
		fmt.Fprintf(&b, `{"sessionId":"s1","type":"assistant","timestamp":%q,"message":{"id":"msg-%d","model":"claude-opus-5-5","role":"assistant","content":[`+
			`{"type":"tool_use","id":"send-%d","name":"SendMessage","input":{"to":"builder-2","summary":"step %d","message":"note %d"}},`+
			`{"type":"tool_use","id":"bash-%d","name":"Bash","input":{"command":"go test ./internal/x%d"}}]}}`+"\n", at.Add(5*time.Second).Format(time.RFC3339), i, i, i, i, i, i)
		fmt.Fprintf(&b, `{"sessionId":"s1","type":"user","timestamp":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"send-%d","content":"sent"}]},"toolUseResult":{"success":true,"msg_id":"m-%d"}}`+"\n", at.Add(8*time.Second).Format(time.RFC3339), i, i)
		fmt.Fprintf(&b, `{"sessionId":"s1","type":"user","timestamp":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"bash-%d","content":"ok"}]}}`+"\n", at.Add(9*time.Second).Format(time.RFC3339), i)
	}
	p := NewParser(written(t, b.Bytes()))
	p.Emit()
	_ = p.Feed(bytes.NewReader(b.Bytes())) //nolint:errcheck // a bytes.Reader does not fail
	if f := p.File(); len(f.Sent) != MaxMessages || len(f.Steps) != MaxSteps {
		t.Fatalf("the session is not past both windows: %d sent of %d, %d steps of %d", len(f.Sent), turns, len(f.Steps), 2*turns)
	}
	state, _, err := p.Checkpoint()
	if err != nil {
		t.Fatalf("a session past both windows: %v", err)
	}
	if len(state) > fact.StateMax {
		t.Errorf("the checkpoint is %d bytes, over the cap of %d", len(state), fact.StateMax)
	}
	t.Logf("%d turns, %d bytes: a checkpoint of %d bytes", turns, b.Len(), len(state))
	continuationUnderItsCap(t)
}

// continuationUnderItsCap is the continuation's half of the bound: the
// continuation a parser carries stays under the cap however long the file,
// with tool calls never answered, ids at their longest and peer messages.
// Measured on 2026-10-24: 36 KB for a 704 MB transcript. Merged here from
// TestAContinuationStaysUnderItsCapHoweverLongTheFile, which asserted the
// same cap on this other growth path.
func continuationUnderItsCap(t *testing.T) {
	t.Helper()
	var b bytes.Buffer
	id := func(s string, k int) string { return fmt.Sprintf("%s_%0*d", s, maxID-8, k) }
	at := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	enc := json.NewEncoder(&b)
	for k := range 3000 {
		ts := at.Add(time.Duration(k) * time.Second).Format(time.RFC3339Nano)
		use := map[string]any{"type": "tool_use", "id": id("toolu", k), "name": "Bash", "input": map[string]any{"command": strings.Repeat("\x02", 400)}}
		_ = enc.Encode(map[string]any{"type": "assistant", "timestamp": ts, "sessionId": id("s", 0), "gitBranch": strings.Repeat("\x01", 200), //nolint:errcheck // a bytes.Buffer does not fail
			"message": map[string]any{"id": id("msg", k), "model": "claude-opus-5-5", "content": []any{use}, "usage": map[string]any{"input_tokens": 1}}})
		_ = enc.Encode(map[string]any{"type": "user", "timestamp": ts, "sessionId": id("s", 0), "promptId": id("p", k), //nolint:errcheck // as above
			"origin": map[string]any{"kind": "peer", "msg_id": id("m", k)}, "message": map[string]any{"role": "user", "content": "x"}})
	}
	p := NewParser("x")
	p.Emit()
	_ = p.Feed(&b) //nolint:errcheck // a bytes.Buffer does not fail
	_ = p.Facts()
	state, _, err := p.Checkpoint()
	if err != nil {
		t.Fatalf("a continuation of unanswered calls over the cap: %v", err)
	}
	if len(state) > fact.StateMax {
		t.Errorf("a continuation of unanswered calls checkpoints at %d bytes, over the cap of %d", len(state), fact.StateMax)
	}
	t.Logf("the checkpoint at its bounds: %d bytes, %d open, %d calls, %d ids", len(state), len(p.e.s.Open), len(p.e.s.Calls), len(p.msgRing))
}

// digested is the digest of b as a parser read in the store's way gives
// it: read to each of cuts, checkpointed, resumed from that checkpoint in
// a parser of its own, or read again from its start where the resume is
// refused, as the cache does, and read on to b's end.
func digested(t *testing.T, path string, b []byte, cuts ...int) []byte {
	t.Helper()
	p := NewParser(path)
	p.Emit()
	from := 0
	for _, n := range cuts {
		_ = p.Feed(bytes.NewReader(b[from:n])) //nolint:errcheck // a bytes.Reader does not fail
		rows := fact.Fold(p.Facts(), MaxSteps, MaxMessages)
		state, at, err := p.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		if p, err = Resume(bytes.NewReader(b), path, state, at, rows); err != nil {
			p, at = NewParser(path), 0
			p.Emit()
		}
		from = int(at)
	}
	_ = p.Feed(bytes.NewReader(b[from:])) //nolint:errcheck // a bytes.Reader does not fail
	return p.Digest()
}

// The checkpoint keeps the sha256's own state over
// the bytes read, so a parser resumed from it, once or again and again,
// and stopped between lines, inside one, or inside one past MaxLine, gives
// the digest of a parser that read the file whole, and that is the sha256
// of the file: no byte digested twice, none left out, and none read again.
//
// What it costs when this fails: the register of where each transcript
// lives holds a digest no read of the file gives, and every check of a
// copy against it says the copy differs.
func TestRollingDigestMatchesWholeRead(t *testing.T) {
	long := append([]byte(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"`), bytes.Repeat([]byte("x"), MaxLine+5)...)
	long = append(long, "\"}}\n"...)
	for k, b := range fixtures(t) {
		at := len(b) / 2
		for at > 0 && b[at-1] != '\n' {
			at--
		}
		plain := b
		b = append(append(append([]byte(nil), b[:at]...), long...), b[at:]...)
		path := written(t, b)
		whole := sha256.Sum256(b)
		if got := digested(t, path, b); !bytes.Equal(got, whole[:]) {
			t.Fatalf("fixture %d read whole digests to %x, not the file's %x", k, got, whole)
		}
		cuts := cutsOf(b, 4, at, len(long))
		for _, n := range cuts {
			if got := digested(t, path, b, n); !bytes.Equal(got, whole[:]) {
				t.Fatalf("fixture %d resumed at %d of %d digests to %x, not %x", k, n, len(b), got, whole)
			}
		}
		slices.Sort(cuts)
		if got := digested(t, path, b, slices.Compact(cuts)...); !bytes.Equal(got, whole[:]) {
			t.Fatalf("fixture %d resumed at each of %v digests to %x, not %x", k, cuts, got, whole)
		}
		// fed a piece at a time, a line held whole only at its end; the
		// fixture without the long line, which would be 600,000 Feeds
		p, want := NewParser(path), sha256.Sum256(plain)
		p.Emit()
		for i := 0; i < len(plain); i += 7 {
			_ = p.Feed(bytes.NewReader(plain[i:min(i+7, len(plain))])) //nolint:errcheck // a bytes.Reader does not fail
		}
		if got := p.Digest(); !bytes.Equal(got, want[:]) {
			t.Fatalf("fixture %d fed 7 bytes at a time digests to %x, not %x", k, got, want)
		}
	}
}

// A transcript written again in place, the same path and a
// head of another content, is read from its start, and its digest with
// it: a resume from the checkpoint of the file it was is refused, and the
// digest is the new file's, never one carried on from the old bytes. The
// rewrite keeps every line but the first, and the first's length, so only
// the head says it is another file.
//
// What it costs when this fails: a transcript Claude rewrote is held to
// the digest of bytes it no longer has.
func TestRewrittenFileRestartsDigest(t *testing.T) {
	for k, b := range fixtures(t) {
		first := bytes.IndexByte(b, '\n') + 1
		if first < 11 || first == len(b) {
			continue
		}
		again := append([]byte(`{"pad":"`+strings.Repeat("y", first-11)+`"}`+"\n"), b[first:]...)
		path := written(t, again)
		want := sha256.Sum256(again)
		for _, n := range []int{first, len(b) / 2, len(b)} {
			p := NewParser(path)
			p.Emit()
			_ = p.Feed(bytes.NewReader(b[:n])) //nolint:errcheck // a bytes.Reader does not fail
			rows := fact.Fold(p.Facts(), MaxSteps, MaxMessages)
			state, at, err := p.Checkpoint()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Resume(bytes.NewReader(again), path, state, at, rows); err == nil {
				t.Errorf("fixture %d: a checkpoint at %d resumed over a file written again in place", k, at)
			}
			q, err := Resume(bytes.NewReader(again), path, state, at, rows)
			if err != nil {
				q, at = NewParser(path), 0
				q.Emit()
			}
			_ = q.Feed(bytes.NewReader(again[at:])) //nolint:errcheck // a bytes.Reader does not fail
			if got := q.Digest(); !bytes.Equal(got, want[:]) {
				t.Errorf("fixture %d rewritten after a checkpoint at %d digests to %x, not the new file's %x", k, at, got, want)
			}
		}
	}
}

// A digest the checkpoint does not carry is unread, nil, never
// the digest of no bytes, and the checkpoint still loads: one written
// before the digest was kept, one whose state is torn, short, of another
// length than its offset or not a sha256's, and a parser that emits no
// facts. None of them panics.
//
// What it costs when this fails: a transcript the index never digested
// whole is registered with a digest, which a copy of it then fails.
func TestADigestTheCheckpointLacksIsUnread(t *testing.T) {
	b, err := os.ReadFile("testdata/hub.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	path := written(t, b)
	plain := NewParser(path)
	_ = plain.Feed(bytes.NewReader(b)) //nolint:errcheck // a bytes.Reader does not fail
	if d := plain.Digest(); d != nil {
		t.Errorf("a parser that emits no facts has a digest %x", d)
	}
	n := len(b) / 2
	for n > 0 && b[n-1] != '\n' {
		n--
	}
	p := NewParser(path)
	p.Emit()
	_ = p.Feed(bytes.NewReader(b[:n])) //nolint:errcheck // a bytes.Reader does not fail
	rows := fact.Fold(p.Facts(), MaxSteps, MaxMessages)
	state, at, err := p.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	var k map[string]any
	if err := json.Unmarshal(state, &k); err != nil {
		t.Fatal(err)
	}
	e := k["C"].(map[string]any)["E"].(map[string]any)
	sum, _ := e["Sum"].(string)
	if sum == "" {
		t.Fatalf("the checkpoint carries no digest: %.200s", state)
	}
	other := sha256.New()
	_, _ = other.Write(b[:n-1])
	short, _ := other.(encoding.BinaryMarshaler).MarshalBinary()
	for name, edit := range map[string]func(map[string]any){
		"written before it":      func(e map[string]any) { delete(e, "Sum"); delete(e, "HeadLen"); delete(e, "HeadSum") },
		"its sum torn":           func(e map[string]any) { e["Sum"] = "c2hhAw==" },
		"its sum not a sha256":   func(e map[string]any) { e["Sum"] = "bm90IGEgaGFzaCdzIHN0YXRlIGF0IGFsbCwgYnV0IGxvbmc=" },
		"its sum of other bytes": func(e map[string]any) { e["Sum"] = short },
		"its head short":         func(e map[string]any) { e["HeadSum"] = "AAAA" },
		"its head long":          func(e map[string]any) { e["HeadLen"] = fact.HeadMax + 1 },
	} {
		e := k["C"].(map[string]any)["E"].(map[string]any)
		was := maps.Clone(e)
		edit(e)
		bad, err := json.Marshal(k)
		k["C"].(map[string]any)["E"] = was
		if err != nil {
			t.Fatal(err)
		}
		q, err := Resume(bytes.NewReader(b), path, bad, at, rows)
		if err != nil {
			t.Errorf("a checkpoint %s did not load: %v", name, err)
			continue
		}
		_ = q.Feed(bytes.NewReader(b[at:])) //nolint:errcheck // a bytes.Reader does not fail
		if d := q.Digest(); d != nil {
			t.Errorf("a checkpoint %s gives the digest %x, not unread", name, d)
		}
		if _, _, err := q.Checkpoint(); err != nil {
			t.Errorf("a checkpoint %s: its parser does not checkpoint: %v", name, err)
		}
	}
}
