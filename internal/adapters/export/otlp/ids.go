package otlp

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
)

// crockford is ULID's alphabet; a ULID is 26 of its characters, 128 bits, the first of them
// 3 bits.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// TraceID is the run's trace id, 32 hex digits: the run's ULID decoded to its 16 bytes, so the
// trace is the run and a resend names the same trace. An id that is not a ULID is hashed, never
// refused: the export is a replay of what was read, and an odd id is still one run's.
func TraceID(runID string) string {
	if b, ok := ulidBytes(runID); ok && !allZero(b[:]) {
		return hex.EncodeToString(b[:])
	}
	sum := sha256.Sum256([]byte("skein/run/" + runID))
	return hex.EncodeToString(sum[:16])
}

// SpanID is a span's id, 16 hex digits, derived from the trace and the span's natural key (the
// run itself, a model call's id, a tool use's id), never a random source: a second build or a
// resend of a run gives each span the id it had.
func SpanID(trace, key string) string {
	sum := sha256.Sum256([]byte(trace + "/" + key))
	b := sum[:8]
	if allZero(b) {
		b[7] = 1
	}
	return hex.EncodeToString(b)
}

// ulidBytes decodes a 26-character ULID into its 128 bits.
func ulidBytes(s string) ([16]byte, bool) {
	var out [16]byte
	s = strings.ToUpper(s)
	if len(s) != 26 || s[0] > '7' {
		return out, false
	}
	var hi, lo uint64 // the 128-bit value, 5 bits a character
	for i := range len(s) {
		v := strings.IndexByte(crockford, s[i])
		if v < 0 {
			return out, false
		}
		hi = hi<<5 | lo>>59
		lo = lo<<5 | uint64(v)
	}
	binary.BigEndian.PutUint64(out[:8], hi)
	binary.BigEndian.PutUint64(out[8:], lo)
	return out, true
}

func allZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}
