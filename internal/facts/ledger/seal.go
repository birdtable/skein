package ledger

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// Genesis is the prev_hash of a machine's first line: 32 zero bytes, as
// lowercase hex (12.7).
const Genesis = "0000000000000000000000000000000000000000000000000000000000000000"

// ErrNotChainable is Seal's refusal of a line whose payload holds a number
// the chain does not hash: one that is not an integer, or an integer past
// plus or minus 2^53, which another verifier reading RFC 8785's numbers as
// float64 would spell differently. Such a value is written as a string.
var ErrNotChainable = errors.New("a number the ledger's chain does not hash")

// maxExact is 2^53, the largest integer every float64 reader holds exactly.
const maxExact = 1 << 53

// Payload is l as the chain hashes it: the line as a JSON object without
// payload_digest, prev_hash and hash, in RFC 8785's canonical form
// (jsontext's Canonicalize). machine and seq are inside it, so a line
// cannot be moved to another place in the chain. A number that is not an
// integer, or is past plus or minus 2^53, is refused with its JSON
// pointer.
func Payload(l Line) ([]byte, error) {
	l.PayloadDigest, l.PrevHash, l.Hash = "", "", ""
	b, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	if err := exactNumbers(b); err != nil {
		return nil, err
	}
	v := jsontext.Value(b)
	if err := v.Canonicalize(); err != nil {
		return nil, err
	}
	return v, nil
}

// Seal is l chained onto prev, the hash of the line before it on its
// machine's chain, or Genesis for the first: payload_digest is sha256 of
// Payload(l), and hash is sha256 of prev's 32 bytes and then the digest's,
// the bytes and not their hex. Seal is pure: it reads no file and no clock,
// and sets neither seq nor machine, which are the caller's.
func Seal(prev string, l Line) (Line, error) {
	p, err := hex.DecodeString(prev)
	if err != nil || len(p) != sha256.Size || !hexLower.MatchString(prev) {
		return Line{}, fmt.Errorf("a ledger line's prev_hash %q is not 32 bytes of lowercase hex", prev)
	}
	payload, err := Payload(l)
	if err != nil {
		return Line{}, err
	}
	digest := sha256.Sum256(payload)
	hash := sha256.Sum256(append(p, digest[:]...))
	l.PayloadDigest = hex.EncodeToString(digest[:])
	l.PrevHash = prev
	l.Hash = hex.EncodeToString(hash[:])
	return l, nil
}

// exactNumbers refuses the first number in the JSON value b that is not
// an integer within plus or minus 2^53, naming it by its JSON pointer.
func exactNumbers(b []byte) error {
	d := jsontext.NewDecoder(bytes.NewReader(b))
	for {
		if d.PeekKind() != '0' {
			if _, err := d.ReadToken(); err != nil {
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			}
			continue
		}
		raw, err := d.ReadValue()
		if err != nil {
			return err
		}
		if n, err := strconv.ParseInt(string(raw), 10, 64); err != nil || n > maxExact || n < -maxExact {
			return fmt.Errorf("a ledger line's %s is %s: %w; write it as a string", d.StackPointer(), raw, ErrNotChainable)
		}
	}
}
