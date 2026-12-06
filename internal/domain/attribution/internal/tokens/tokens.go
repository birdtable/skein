// Package tokens turns what a hook measured at the edge, the bytes of a text,
// into tokens. The runtime's own count is used where it states one for the
// same text; otherwise the count is an estimate by one stated rule, and the
// line says which it is. It does no I/O.
package tokens

// The methods a count carries on its cost line.
const (
	// Measured is a count the runtime stated for the same text.
	Measured = "measured"
	// Estimated is a count worked out from bytes by BytesPerToken.
	Estimated = "estimated"
)

// BasisBytesRatio is the basis of an estimate: the bytes divided by
// BytesPerToken, rounded up.
const BasisBytesRatio = "bytes_ratio"

// BytesPerToken is the one ratio every estimate uses. Four bytes a token is
// the usual figure for English text and code; a line that needs a better one
// takes the runtime's count instead.
const BytesPerToken = 4

// Count is a number of tokens and how it was come by. Basis is empty for a
// measured count and names the rule for an estimate.
type Count struct {
	Tokens int64
	Method string
	Basis  string
}

// FromBytes is the tokens for a text of n bytes. Where the runtime stated a
// count for that same text (stated, with ok), the count is the runtime's and
// is measured; otherwise it is n over BytesPerToken, rounded up, and is
// estimated by bytes_ratio. A negative n is no text, 0 tokens.
func FromBytes(n int64, stated int64, ok bool) Count {
	if ok && stated >= 0 {
		return Count{Tokens: stated, Method: Measured}
	}
	if n < 0 {
		n = 0
	}
	return Count{Tokens: (n + BytesPerToken - 1) / BytesPerToken, Method: Estimated, Basis: BasisBytesRatio}
}
