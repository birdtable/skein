package tokens

import "testing"

// A hook knows bytes, not tokens. A count the runtime stated for the same
// text is used as it is and marked measured; without one the count is the
// bytes over BytesPerToken, rounded up, marked estimated with its rule, so
// every cost line says which it is.
//
// What it costs when this fails: an estimate reads as the runtime's own
// count, and a budget is held to a number nobody measured.
func TestTokensFromBytes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		bytes  int64
		stated int64
		ok     bool
		want   Count
	}{
		{"the runtime's count", 4000, 873, true, Count{Tokens: 873, Method: Measured}},
		{"the runtime's count of nothing", 4000, 0, true, Count{Tokens: 0, Method: Measured}},
		{"no count: an estimate", 4000, 0, false, Count{Tokens: 1000, Method: Estimated, Basis: BasisBytesRatio}},
		{"an estimate rounds up", 4001, 0, false, Count{Tokens: 1001, Method: Estimated, Basis: BasisBytesRatio}},
		{"no bytes", 0, 0, false, Count{Tokens: 0, Method: Estimated, Basis: BasisBytesRatio}},
		{"a negative byte count is no text", -8, 0, false, Count{Tokens: 0, Method: Estimated, Basis: BasisBytesRatio}},
		{"a negative stated count is no count", 8, -1, true, Count{Tokens: 2, Method: Estimated, Basis: BasisBytesRatio}},
	} {
		if got := FromBytes(c.bytes, c.stated, c.ok); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
