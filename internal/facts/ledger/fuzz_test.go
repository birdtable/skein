package ledger

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"reflect"
	"testing"
)

// FuzzPayload reads a raw line as chained reads the log's head, since a
// person may have edited runs.jsonl, and holds Payload to RFC 8785 for any
// line that parses: the payload is a fixed point of jsontext's
// Canonicalize, it parses back to a Line equal to the one read, whose
// payload is the same bytes, and no input panics. A payload Payload
// refuses, as ErrNotChainable or a value jsontext will not canonicalize, is
// fine. The corpus holds RFC 8785's samples and a line with a lone
// surrogate (testdata/fuzz/FuzzPayload).
//
// What it costs when this fails: a line hashes one way when written and
// another when verified, or an edited head line stops every append.
func FuzzPayload(f *testing.F) {
	f.Fuzz(func(t *testing.T, line []byte) {
		var l Line
		if json.Unmarshal(line, &l) != nil {
			return
		}
		p, err := Payload(l)
		if err != nil {
			return
		}
		again := jsontext.Value(bytes.Clone(p))
		if err := again.Canonicalize(); err != nil || !bytes.Equal(again, p) {
			t.Fatalf("the payload is not canonical (%v):\n%s\ncanonical:\n%s", err, p, again)
		}
		var back Line
		if err := json.Unmarshal(p, &back); err != nil {
			t.Fatalf("the payload does not parse back: %v\n%s", err, p)
		}
		if q, err := Payload(back); err != nil || !bytes.Equal(q, p) {
			t.Fatalf("the payload read back is another payload (%v):\n%s\nwant\n%s", err, q, p)
		}
		if !sameLine(l, back) {
			t.Fatalf("the payload parses to another line:\n%+v\nwant\n%+v", fields(back), fields(l))
		}
	})
}

// sameLine is whether a and b are one line but for their chain fields and
// the order their keys were read in, with their times as instants.
func sameLine(a, b Line) bool {
	if !a.At.Equal(b.At) {
		return false
	}
	for _, l := range []*Line{&a, &b} {
		l.PayloadDigest, l.PrevHash, l.Hash, l.keys = "", "", "", nil
		l.At = l.At.UTC()
	}
	return reflect.DeepEqual(a, b)
}
