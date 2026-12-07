package record

import (
	"math"
	"testing"
)

// A line is priced from its row to the billionth, and has no money, not a
// zero, where there is no price.
//
// What it costs when this fails: spend is summed from a wrong amount, or a
// line nobody priced reads as free.
func TestPriceLine(t *testing.T) {
	t.Parallel()
	rate := func(n Nanos) *Nanos { return &n }
	full := Price{
		Currency: "USD", In: rate(3_000_000_000), Out: rate(15_000_000_000), CacheRead: rate(300_000_000),
		CacheWrite5m: rate(3_750_000_000), CacheWrite1h: rate(6_000_000_000),
	}
	noCache := Price{In: full.In, Out: full.Out}
	euro := full
	euro.Currency = "EUR"
	used := LineUsage{TokensIn: 1000, TokensOut: 200, CacheRead: 10_000, Cache5m: 400, Cache1h: 100}
	for _, c := range []struct {
		name  string
		usage LineUsage
		price *Price
		want  *Nanos
	}{
		{"every kind of token", used, &full, rate(11_100_000)},
		{"no price list", used, nil, nil},
		{"a rate it needs is unknown", used, &noCache, nil},
		{"a rate it does not need is unknown", LineUsage{TokensIn: 1}, &noCache, rate(3000)},
		{"no tokens", LineUsage{}, &full, rate(0)},
		{"another currency", used, &euro, nil},
		{"half a billionth rounds up", LineUsage{TokensIn: 1}, &Price{In: rate(500_000)}, rate(1)},
		{"under half rounds down", LineUsage{TokensIn: 1}, &Price{In: rate(499_999)}, rate(0)},
		{"a product past int64", LineUsage{TokensIn: 1_000_000_000}, &Price{In: rate(1_000_000_000_000)}, rate(1_000_000_000_000_000)},
		{"an amount past int64", LineUsage{TokensIn: math.MaxInt64}, &full, nil},
	} {
		got := PriceLine(c.usage, c.price)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			show := func(n *Nanos) any {
				if n == nil {
					return "none"
				}
				return *n
			}
			t.Errorf("%s: %v, want %v", c.name, show(got), show(c.want))
		}
	}
}
