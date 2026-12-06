package ledger

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"testing"
	"time"
)

// fuzzChain is three lines chained from Genesis, each with data as its
// reason, sealed and marshalled as Append does: a whole log. long is the
// number of the first line past MaxLine, which Append would refuse to
// write, or 0 where it would keep all three.
func fuzzChain(t *testing.T, data []byte) (out []byte, long int) {
	t.Helper()
	prev := Genesis
	for i, agent := range []string{"hub", "builder-2", "hub"} {
		l, err := Seal(prev, Line{Schema: Schema, At: time.Date(2026, 11, 2, 9, i, 0, 0, time.UTC), Project: "acme", Agent: agent,
			Action: Sent, Reason: string(data), By: "operator", Machine: "box", Seq: int64(i + 1)})
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > MaxLine && long == 0 {
			long = i + 1
		}
		out, prev = append(append(out, b...), '\n'), l.Hash
	}
	return out, long
}

// sameValues is whether a and b are logs of the same lines, each the same
// JSON value however it is spelled: what the chain hashes is the canonical
// form, so a byte that spells one value another way changes nothing it
// holds.
func sameValues(a, b []byte) bool {
	as, bs := bytes.Split(a, []byte("\n")), bytes.Split(b, []byte("\n"))
	if len(as) != len(bs) {
		return false
	}
	for i := range as {
		x, y := jsontext.Value(bytes.Clone(as[i])), jsontext.Value(bytes.Clone(bs[i]))
		if bytes.Equal(x, y) {
			continue
		}
		if x.Canonicalize() != nil || y.Canonicalize() != nil || !bytes.Equal(x, y) {
			return false
		}
	}
	return true
}

// Verify never panics on any bytes, holds a log of three lines chained
// from the input, and fails that log with one byte changed at an offset
// the input chooses, unless the change spells the same values another way.
// Where the input makes a line longer than MaxLine, as a long reason or
// bytes that are not UTF-8 can, Verify instead names the first such line
// BadLine, after the lines before it held, and gives no error; no byte is
// changed then. The seed seed-overlong-line is such an input.
// The seed testdata/fuzz/FuzzVerify/seed-flipped-hash changes a digit of
// the last line's hash, which only the hash check catches: no line after
// it links to it.
//
// What it costs when this fails: an edited ledger reads as whole, or a
// ledger someone edited by hand takes the verifier down.
func FuzzVerify(f *testing.F) {
	f.Add([]byte("a note from hub, 41 characters"), uint32(0), byte(1))
	f.Add([]byte("<&>   \xff"), uint32(97), byte(0x20))
	f.Fuzz(func(t *testing.T, data []byte, at uint32, mask byte) {
		if _, err := Verify(bytes.NewReader(data)); err != nil {
			t.Fatalf("Verify of a reader that never fails gave %v", err)
		}
		log, long := fuzzChain(t, data)
		if long > 0 {
			rep, err := Verify(bytes.NewReader(log))
			if err != nil || rep.First == nil || *rep.First != (Failure{Line: long, Kind: BadLine}) || rep.Lines != long {
				t.Fatalf("a chain whose line %d is past MaxLine: %+v, first %+v, %v", long, rep, rep.First, err)
			}
			return
		}
		if rep, err := Verify(bytes.NewReader(log)); err != nil || rep.First != nil || rep.Lines != 3 {
			t.Fatalf("a chain of three: %+v, first %+v, %v", rep, rep.First, err)
		}
		if mask == 0 {
			return
		}
		i := int(at % uint32(len(log)))
		changed := bytes.Clone(log)
		changed[i] ^= mask
		rep, err := Verify(bytes.NewReader(changed))
		if err != nil {
			t.Fatal(err)
		}
		if rep.First == nil && !sameValues(log, changed) {
			t.Fatalf("byte %d changed from %q to %q and Verify passed:\n%s", i, log[i], changed[i], changed)
		}
	})
}
