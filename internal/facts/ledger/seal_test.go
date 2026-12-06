package ledger

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Genesis is 32 zero bytes, as the vectors' first prev_hash is.
func TestGenesisIsThirtyTwoZeroBytes(t *testing.T) {
	t.Parallel()
	if Genesis != strings.Repeat("00", sha256.Size) {
		t.Errorf("Genesis is %s", Genesis)
	}
}

// Seal reproduces every digest and hash of the six vectors, which jq and
// sha256sum made: each vector's payload, read as a Line and sealed onto
// the vector before's hash, gives the vector's payload text, digest and
// hash, the first onto Genesis.
//
// What it costs when this fails: the writer chains lines no other
// verifier recomputes, and a chain that checks out in skein proves nothing
// outside it.
func TestSealMatchesTheVectors(t *testing.T) {
	t.Parallel()
	prev := Genesis
	for i, v := range vectors(t) {
		line := i + 1
		var l Line
		if err := json.Unmarshal([]byte(v.Payload), &l); err != nil {
			t.Fatalf("line %d: %v", line, err)
		}
		p, err := Payload(l)
		if err != nil {
			t.Fatalf("line %d: %v", line, err)
		}
		if string(p) != v.Payload {
			t.Errorf("line %d: the payload is\n%s\nwant\n%s", line, p, v.Payload)
		}
		s, err := Seal(prev, l)
		if err != nil {
			t.Fatalf("line %d: %v", line, err)
		}
		if s.PayloadDigest != v.PayloadDigest || s.PrevHash != v.PrevHash || s.Hash != v.Hash {
			t.Errorf("line %d: sealed as digest %s prev %s hash %s, want %s %s %s",
				line, s.PayloadDigest, s.PrevHash, s.Hash, v.PayloadDigest, v.PrevHash, v.Hash)
		}
		again, err := Seal(prev, s)
		if err != nil || again.Hash != s.Hash {
			t.Errorf("line %d: a sealed line sealed again hashes as %s (%v), want %s: the chain fields are hashed", line, again.Hash, err, s.Hash)
		}
		prev = v.Hash
	}
}

// A payload with a float, or an integer past 2^53, is refused with the
// field's JSON pointer, wherever the number is: an RFC 8785 reader holds
// such a number as a float64, so two verifiers could spell it two ways.
// An integer of exactly 2^53 is hashed.
//
// What it costs when this fails: a line whose hash another verifier
// cannot recompute is chained, and every line after it reads as broken.
func TestSealRefusesAFloat(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ extra, ptr string }{
		{`"ratio":0.5`, "/ratio"},
		{`"ratio":1e3`, "/ratio"},
		{`"bytes":9007199254740993`, "/bytes"},
		{`"bytes":-9007199254740993`, "/bytes"},
		{`"deep":{"list":[1,2,{"x":2.5}]}`, "/deep/list/2/x"},
		{`"deep":{"list":[1,2.5]}`, "/deep/list/1"},
	} {
		var l Line
		if err := json.Unmarshal([]byte(`{"schema":2,"at":"2026-11-02T09:00:00Z","project":"acme","action":"started","reason":"r",`+c.extra+`}`), &l); err != nil {
			t.Fatal(err)
		}
		_, err := Seal(Genesis, l)
		if !errors.Is(err, ErrNotChainable) || !strings.Contains(err.Error(), c.ptr+" ") {
			t.Errorf("%s: sealed with %v, want a refusal naming %s", c.extra, err, c.ptr)
		}
	}
	var l Line
	if err := json.Unmarshal([]byte(`{"schema":2,"at":"2026-11-02T09:00:00Z","project":"acme","action":"started","reason":"r","bytes":9007199254740992,"big":"9007199254740993"}`), &l); err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(Genesis, l); err != nil {
		t.Errorf("2^53, and a bigger integer as a string, were refused: %v", err)
	}
}

// A prev_hash that is not 32 bytes of lowercase hex is refused: the chain
// is over bytes, and a head read wrong is not a genesis.
func TestSealRefusesABadPrev(t *testing.T) {
	t.Parallel()
	for _, prev := range []string{"", "00", strings.ToUpper(Genesis[:62]) + "AB", Genesis + "00", strings.Repeat("zz", 32)} {
		if _, err := Seal(prev, Line{Action: "started"}); err == nil {
			t.Errorf("prev %q was taken", prev)
		}
	}
}
