package ledger

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// appendDirs is a state folder of the test's own.
func appendDirs(t *testing.T) paths.Dirs {
	t.Helper()
	return paths.Dirs{State: t.TempDir()}
}

// started is a line Append takes.
func started(agent string) Line {
	return Line{At: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), Project: "acme", Agent: agent, Action: Started, Reason: "declared and not running", By: "operator"}
}

// logLines is every line of the log in d, as written.
func logLines(t *testing.T, d paths.Dirs) [][]byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(d.State, FileName))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		out = append(out, bytes.Clone(sc.Bytes()))
	}
	return out
}

// checkChain fails unless lines are one chain from Genesis: seq 1 on with
// no gap, each prev_hash the line before's hash, and each digest and hash
// Seal's.
func checkChain(t *testing.T, lines [][]byte) {
	t.Helper()
	prev := Genesis
	for i, b := range lines {
		var l Line
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if l.Seq != int64(i+1) || l.PrevHash != prev {
			t.Fatalf("line %d: seq %d and prev_hash %s, want seq %d onto %s", i+1, l.Seq, l.PrevHash, i+1, prev)
		}
		s, err := Seal(prev, l)
		if err != nil || s.PayloadDigest != l.PayloadDigest || s.Hash != l.Hash {
			t.Fatalf("line %d: sealed again as %s %s (%v), written as %s %s", i+1, s.PayloadDigest, s.Hash, err, l.PayloadDigest, l.Hash)
		}
		prev = l.Hash
	}
}

// Two hundred lines appended by eight goroutines, each Append with its own
// descriptor, are one chain: seq 1 to 200 with no gap, and no two lines on
// one head.
//
// What it costs when this fails: two writers take the same prev_hash, and
// the chain forks on the first busy minute.
func TestConcurrentAppend(t *testing.T) {
	t.Parallel()
	d := appendDirs(t)
	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for w := range 8 {
		wg.Go(func() {
			for range 25 {
				errs <- Append(d, started("builder-"+string(rune('0'+w))))
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	lines := logLines(t, d)
	if len(lines) != 200 {
		t.Fatalf("%d lines, want 200", len(lines))
	}
	checkChain(t, lines)
}

// A line longer than MaxLine, 8 KiB, is refused and nothing is written.
//
// What it costs when this fails: a reason pasted whole fills the ledger,
// and a line longer than the tail read is a head no append can find.
func TestAppendRefusesALongLine(t *testing.T) {
	t.Parallel()
	d := appendDirs(t)
	if err := Append(d, started("hub")); err != nil {
		t.Fatal(err)
	}
	long := started("builder-2")
	long.Reason = strings.Repeat("r", 8<<10)
	if err := Append(d, long); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("a long line was taken: %v", err)
	}
	if lines := logLines(t, d); len(lines) != 1 {
		t.Errorf("%d lines after a refusal, want 1", len(lines))
	}
}

// A torn last line, which a crash in another writer leaves, is ended, and
// the next line chains to the whole line before it.
//
// What it costs when this fails: a crash mid-write forks the chain or glues
// the next line to the torn one.
func TestAppendChainsPastATornLine(t *testing.T) {
	t.Parallel()
	d := appendDirs(t)
	for _, a := range []string{"hub", "builder-2"} {
		if err := Append(d, started(a)); err != nil {
			t.Fatal(err)
		}
	}
	whole := logLines(t, d)
	f, err := os.OpenFile(filepath.Join(d.State, FileName), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"schema":2,"at":"2026-11-02T09:`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Append(d, started("reviewer")); err != nil {
		t.Fatal(err)
	}
	lines := logLines(t, d)
	if len(lines) != 4 || string(lines[2]) != `{"schema":2,"at":"2026-11-02T09:` {
		t.Fatalf("the torn line was not ended and kept: %q", lines)
	}
	checkChain(t, [][]byte{whole[0], whole[1], lines[3]})
}

// A log whose last line carries no hash, as every line an older skein wrote,
// starts the chain again: seq 1 onto Genesis.
//
// What it costs when this fails: the first chained line on a machine with a
// ledger chains onto a hash that is not there, and never verifies.
func TestAppendStartsAChainAfterAnUnchainedLine(t *testing.T) {
	t.Parallel()
	d := appendDirs(t)
	old := `{"schema":1,"at":"2026-11-01T09:00:00Z","project":"acme","agent":"hub","action":"started","reason":"declared and not running"}` + "\n"
	if err := os.WriteFile(filepath.Join(d.State, FileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"hub", "builder-2"} {
		if err := Append(d, started(a)); err != nil {
			t.Fatal(err)
		}
	}
	lines := logLines(t, d)
	if len(lines) != 3 || string(lines[0])+"\n" != old {
		t.Fatalf("the old line was not kept: %q", lines)
	}
	checkChain(t, lines[1:])
}

// An integer past 2^53, a nanosecond time or a byte count, is written as a
// string, and the line's digest recomputes with jsontext's RFC 8785 form
// alone; written as a number, the line is refused and nothing is written.
//
// What it costs when this fails: a verifier that reads numbers as float64
// recomputes another digest, and the chain breaks outside skein.
func TestAppendWritesABigIntegerAsAString(t *testing.T) {
	t.Parallel()
	d := appendDirs(t)
	const at = `{"schema":2,"at":"2026-11-02T09:00:00Z","project":"acme","agent":"hub","action":"started","reason":"r",`
	var big, num Line
	if err := json.Unmarshal([]byte(at+`"bytes":"9007199254740993"}`), &big); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(at+`"bytes":9007199254740993}`), &num); err != nil {
		t.Fatal(err)
	}
	if err := Append(d, num); err == nil {
		t.Error("an integer past 2^53 as a number was taken")
	}
	if err := Append(d, big); err != nil {
		t.Fatal(err)
	}
	lines := logLines(t, d)
	if len(lines) != 1 || !bytes.Contains(lines[0], []byte(`"bytes":"9007199254740993"`)) {
		t.Fatalf("the log is %q", lines)
	}
	var obj map[string]jsontext.Value
	if err := json.Unmarshal(lines[0], &obj); err != nil {
		t.Fatal(err)
	}
	digest := string(obj["payload_digest"])
	delete(obj, "payload_digest")
	delete(obj, "prev_hash")
	delete(obj, "hash")
	b, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	v := jsontext.Value(b)
	if err := v.Canonicalize(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(v)
	if want := `"` + hex.EncodeToString(sum[:]) + `"`; digest != want {
		t.Errorf("payload_digest is %s, jsontext's form hashes to %s", digest, want)
	}
}

// AppendContext with a context already done writes no line and says why:
// a command that was told to stop leaves the log as it was.
//
// What it costs when this fails: a run cancelled by its person still
// writes into the ledger, or waits out appendWait on a lock it no longer
// needs.
func TestAppendContextRefusesADoneContext(t *testing.T) {
	t.Parallel()
	d := appendDirs(t)
	if err := Append(d, started("hub")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := AppendContext(ctx, d, started("builder-2")); !errors.Is(err, context.Canceled) {
		t.Errorf("AppendContext of a cancelled context = %v, want context.Canceled", err)
	}
	if lines := logLines(t, d); len(lines) != 1 {
		t.Errorf("a cancelled append wrote: %d lines, want the 1 before it", len(lines))
	}
}
