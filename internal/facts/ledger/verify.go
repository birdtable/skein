package ledger

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"io"
	"strconv"
)

// A Kind is how a ledger line breaks its chain (12.7).
type Kind string

// The kinds Verify names.
const (
	// BadLine is a line that is not one JSON object, has only some of the
	// chain's fields, holds a number the chain does not hash, or has no
	// chain fields after the chain has begun.
	BadLine Kind = "bad_line"
	// SeqGap is a seq that is not the line before's plus one, or 1 for
	// the chain's first line.
	SeqGap Kind = "seq_gap"
	// PrevHashKind is a prev_hash that is not the line before's hash, or
	// Genesis for the chain's first line.
	PrevHashKind Kind = keyPrev
	// DigestKind is a payload_digest that is not sha256 of the line's
	// canonical payload.
	DigestKind Kind = "digest"
	// HashKind is a hash that is not sha256 of prev_hash's bytes and the
	// digest's.
	HashKind Kind = keyHash
	// TornTail is a last line with no newline: reported, and left to the
	// reader of the log to decide.
	TornTail Kind = "torn_tail"
)

// A Failure is the first line that breaks the chain: its number in the
// stream from 1, its seq where it could be read, and how it breaks.
type Failure struct {
	Line int
	Seq  int64
	Kind Kind
}

// A Report is what Verify read: the lines, through the first failure
// where there is one; the unchained lines before the chain's first, which
// an older skein wrote and are no failure; the hash of the last line that
// held; and the first failure, nil when the chain holds.
type Report struct {
	Lines     int
	Unchained int
	Head      string
	First     *Failure
}

// Verify reads a ledger stream once, a line at a time in constant memory,
// and names the first line that breaks the chain. It works on each line's
// raw object, never on Line, so a field a later skein adds is hashed too:
// the payload is the object without payload_digest, prev_hash and hash,
// in RFC 8785's canonical form, as Seal hashes it. The chain starts at seq
// 1 onto Genesis; the lines before it with no chain fields are counted as
// Unchained. The error is only the reader's: a broken chain is the
// Report's First.
func Verify(r io.Reader) (Report, error) {
	br := bufio.NewReaderSize(r, MaxLine+1)
	var rep Report
	var seq int64
	for {
		line, torn, err := nextLine(br)
		if errors.Is(err, io.EOF) {
			return rep, nil
		}
		if err != nil {
			return rep, err
		}
		rep.Lines++
		fail := func(s int64, k Kind) (Report, error) {
			rep.First = &Failure{Line: rep.Lines, Seq: s, Kind: k}
			return rep, nil
		}
		if torn {
			return fail(0, TornTail)
		}
		c, ok := readChained(line)
		switch {
		case !ok:
			return fail(0, BadLine)
		case c.unchained && rep.Head == "":
			rep.Unchained++
			continue
		case c.unchained:
			return fail(0, BadLine)
		}
		want, prev := seq+1, rep.Head
		if prev == "" {
			want, prev = 1, Genesis
		}
		if k := c.check(want, prev); k != "" {
			return fail(c.seq, k)
		}
		seq, rep.Head = c.seq, c.hash
	}
}

// nextLine is the stream's next line without its newline, read into br's
// buffer: a line longer than MaxLine is read to its end and given as nil,
// which no check passes. torn is a last line with no newline.
func nextLine(br *bufio.Reader) (line []byte, torn bool, err error) {
	line, err = br.ReadSlice('\n')
	long := false
	for errors.Is(err, bufio.ErrBufferFull) {
		long = true
		_, err = br.ReadSlice('\n')
	}
	switch {
	case err == nil && long:
		return nil, false, nil
	case err == nil:
		return line[:len(line)-1], false, nil
	case errors.Is(err, io.EOF) && (long || len(line) > 0):
		return nil, true, nil
	}
	return nil, false, err
}

// The chain's keys on a line: the three the payload leaves out, and seq.
const (
	keyDigest   = "payload_digest"
	keyPrev     = "prev_hash"
	keyHash     = "hash"
	keySeq      = "seq"
	chainHashes = 3
)

// chainedLine is a line's chain fields, as written, and its payload's
// digest, as Verify works it out.
type chainedLine struct {
	unchained          bool
	seq                int64
	digest, prev, hash string
	payloadDigest      [sha256.Size]byte
}

// readChained reads line as one JSON object with no name twice; ok is
// false for anything else, for a line with only some of the chain's
// fields, and for a payload Seal would refuse.
func readChained(line []byte) (chainedLine, bool) {
	var payload bytes.Buffer
	f, ok := splitLine(line, jsontext.NewEncoder(&payload))
	if !ok {
		return chainedLine{}, false
	}
	c := f.chainedLine
	if f.hashes == 0 && !f.hasSeq {
		c.unchained = true
		return c, true
	}
	p := jsontext.Value(bytes.TrimSpace(payload.Bytes()))
	if !f.hasSeq || f.hashes != chainHashes || p.Canonicalize() != nil || exactNumbers(p) != nil {
		return c, false
	}
	c.payloadDigest = sha256.Sum256(p)
	return c, true
}

// splitFields is what splitLine keeps of a line: its chain fields, and how
// many of the three hashes and whether a seq it had.
type splitFields struct {
	chainedLine
	hashes int
	hasSeq bool
}

// splitLine walks line, one JSON object, writing each member but the
// chain's three hashes to e as one object, the payload, and keeping the
// hashes and the seq; ok is false for anything else.
func splitLine(line []byte, e *jsontext.Encoder) (f splitFields, ok bool) {
	d := jsontext.NewDecoder(bytes.NewReader(line))
	if t, err := d.ReadToken(); err != nil || t.Kind() != '{' || e.WriteToken(jsontext.BeginObject) != nil {
		return f, false
	}
	for d.PeekKind() != '}' {
		if !f.member(d, e) {
			return f, false
		}
	}
	if _, err := d.ReadToken(); err != nil || e.WriteToken(jsontext.EndObject) != nil {
		return f, false
	}
	_, err := d.ReadToken()
	return f, errors.Is(err, io.EOF)
}

// member reads d's next name and value: a chain hash is kept, and any
// other member written to e, a seq kept as well.
func (f *splitFields) member(d *jsontext.Decoder, e *jsontext.Encoder) bool {
	name, err := d.ReadToken()
	if err != nil {
		return false
	}
	name = name.Clone() // a token is the decoder's only until its next read
	v, err := d.ReadValue()
	if err != nil {
		return false
	}
	switch k := name.String(); k {
	case keyDigest, keyPrev, keyHash:
		s, ok := hexField(v)
		if !ok {
			return false
		}
		f.hashes++
		*f.field(k) = s
		return true
	case keySeq:
		n, err := strconv.ParseInt(string(v), 10, 64)
		if err != nil {
			return false
		}
		f.seq, f.hasSeq = n, true
	}
	return e.WriteToken(name) == nil && e.WriteValue(v) == nil
}

// field is where the chain hash named k is kept.
func (c *chainedLine) field(k string) *string {
	switch k {
	case keyDigest:
		return &c.digest
	case keyPrev:
		return &c.prev
	}
	return &c.hash
}

// hexField is v as 32 bytes of lowercase hex, the only spelling the chain
// writes.
func hexField(v jsontext.Value) (string, bool) {
	var s string
	if v.Kind() != '"' || jsonString(v, &s) != nil || len(s) != 2*sha256.Size || !hexLower.MatchString(s) {
		return "", false
	}
	return s, true
}

// jsonString is v, a JSON string, unquoted.
func jsonString(v jsontext.Value, s *string) error {
	t, err := jsontext.NewDecoder(bytes.NewReader(v)).ReadToken()
	if err != nil {
		return err
	}
	*s = t.String()
	return nil
}

// check is how c breaks a chain whose next line has seq want and
// prev_hash prev, or "" when it holds: the seq first, then the link, then
// the digest, then the hash.
func (c chainedLine) check(want int64, prev string) Kind {
	switch {
	case c.seq != want:
		return SeqGap
	case c.prev != prev:
		return PrevHashKind
	case hex.EncodeToString(c.payloadDigest[:]) != c.digest:
		return DigestKind
	}
	p, _ := hex.DecodeString(c.prev)    //nolint:errcheck // hexField held it to 32 bytes of hex
	dg, _ := hex.DecodeString(c.digest) //nolint:errcheck // hexField held it to 32 bytes of hex
	if h := sha256.Sum256(append(p, dg...)); hex.EncodeToString(h[:]) != c.hash {
		return HashKind
	}
	return ""
}
