package ledger

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// A vector is one link of testdata/chain-vectors.jsonl, which jq and
// sha256sum made (testdata/README.md): no code of skein's wrote a byte of
// it.
type vector struct {
	N             int    `json:"n"`
	Payload       string `json:"payload"`
	PayloadDigest string `json:"payload_digest"`
	PrevHash      string `json:"prev_hash"`
	Hash          string `json:"hash"`
}

// vectors is the file's six links, in order.
func vectors(t *testing.T) []vector {
	t.Helper()
	f, err := os.Open("testdata/chain-vectors.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []vector
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var v vector
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("line %d: %v", len(out)+1, err)
		}
		out = append(out, v)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(out) != 6 {
		t.Fatalf("%d vectors, want 6", len(out))
	}
	return out
}

// sha256Hex is sha256 of b, as lowercase hex.
func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// The vectors are arithmetic: each payload_digest is sha256 of its payload
// text, each hash is sha256 of prev_hash's 32 bytes and then the digest's,
// the first prev_hash is 32 zero bytes, and every other is the line
// before's hash. crypto/sha256 alone recomputes them.
//
// What it costs when this fails: the writer and the verifier are held to
// an answer that is not sha256's, and agree with each other on a wrong
// chain.
func TestTheVectorsAreArithmetic(t *testing.T) {
	prev := strings.Repeat("00", sha256.Size)
	for i, v := range vectors(t) {
		line := i + 1
		if v.N != line {
			t.Errorf("line %d: n is %d", line, v.N)
		}
		if got := sha256Hex([]byte(v.Payload)); got != v.PayloadDigest {
			t.Errorf("line %d: payload_digest is %s, sha256 of the payload is %s", line, v.PayloadDigest, got)
		}
		if v.PrevHash != prev {
			t.Errorf("line %d: prev_hash is %s, the line before's hash is %s", line, v.PrevHash, prev)
		}
		p, perr := hex.DecodeString(v.PrevHash)
		d, derr := hex.DecodeString(v.PayloadDigest)
		if perr != nil || derr != nil || len(p) != sha256.Size || len(d) != sha256.Size {
			t.Fatalf("line %d: prev_hash or payload_digest is not 32 bytes of hex", line)
		}
		if got := sha256Hex(append(p, d...)); got != v.Hash {
			t.Errorf("line %d: hash is %s, sha256(prev_hash || payload_digest) is %s", line, v.Hash, got)
		}
		prev = v.Hash
	}
}

// Each vector's payload text is canonical JSON: an object, compact, with
// every object's keys in order at every depth, and no number that is not
// an integer. A canonicalizer that is not jq's is held to the same text.
//
// What it costs when this fails: a digest is of one spelling of a line,
// and a verifier that spells it another way finds every link broken.
func TestTheVectorsAreCanonical(t *testing.T) {
	for i, v := range vectors(t) {
		line := i + 1
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(v.Payload)); err != nil {
			t.Errorf("line %d: the payload is not JSON: %v", line, err)
			continue
		}
		if compact.String() != v.Payload {
			t.Errorf("line %d: the payload has space between its tokens:\n%s", line, v.Payload)
		}
		if !strings.HasPrefix(v.Payload, "{") {
			t.Errorf("line %d: the payload is not an object", line)
		}
		d := json.NewDecoder(strings.NewReader(v.Payload))
		d.UseNumber()
		if err := canonical(d); err != nil {
			t.Errorf("line %d: %v", line, err)
		}
	}
}

// canonical reads one value from d and says where its keys are out of
// order or a number is not an integer.
func canonical(d *json.Decoder) error {
	tok, err := d.Token()
	if err != nil {
		return err
	}
	switch tok := tok.(type) {
	case json.Delim:
		if tok == '[' {
			for d.More() {
				if err := canonical(d); err != nil {
					return err
				}
			}
			_, err := d.Token()
			return err
		}
		return canonicalObject(d)
	case json.Number:
		if strings.ContainsAny(tok.String(), ".eE") {
			return fmt.Errorf("the number %s is not an integer", tok)
		}
	}
	return nil
}

// canonicalObject reads an object's keys and values after its '{'.
func canonicalObject(d *json.Decoder) error {
	last := ""
	for first := true; d.More(); first = false {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		if !first && key <= last {
			return fmt.Errorf("the key %q comes after %q", key, last)
		}
		last = key
		if err := canonical(d); err != nil {
			return err
		}
	}
	if _, err := d.Token(); err != nil {
		return errors.New("an object does not end")
	}
	return nil
}
