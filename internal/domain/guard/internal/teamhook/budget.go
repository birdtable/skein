package teamhook

import (
	"fmt"
	"math"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// BytesPerToken is how output is counted against a token budget: its
// bytes over four.
const BytesPerToken = 4

// A Budget is a hook's share: the tokens its output may count and the
// milliseconds it may take. 0 is a limit the budget does not set.
type Budget struct {
	Tokens int64
	Ms     int64
}

// Tokens is what out counts against a budget.
func Tokens(out []byte) int64 { return int64(len(out)) / BytesPerToken }

// limit is the budget's time, or no limit at all when it sets none.
func (b Budget) limit() time.Duration {
	if b.Ms <= 0 {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(b.Ms) * time.Millisecond
}

// over says how res went over b, or "" when it is within it.
func (b Budget) over(res hookrunner.Result) string {
	if res.Elapsed > b.limit() {
		return fmt.Sprintf("it took %dms, over its budget of %dms", res.Elapsed.Milliseconds(), b.Ms)
	}
	if n := Tokens(res.Stdout); b.Tokens > 0 && n > b.Tokens {
		return fmt.Sprintf("its output counts %d tokens, over its budget of %d", n, b.Tokens)
	}
	return ""
}

// cut is out within the token budget.
func (b Budget) cut(out []byte) []byte {
	if n := b.Tokens * BytesPerToken; b.Tokens > 0 && int64(len(out)) > n {
		return out[:n]
	}
	return out
}
