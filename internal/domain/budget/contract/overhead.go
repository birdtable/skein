// Package contract is what other packages take from domain/budget:
// skein's own overhead budget, the one number the view measures
// skein against. It imports only the standard library.
package contract

// An Overhead is skein's own budget: the share of tokens it may use of what
// the fleet uses, and the p99 of a hook's run time in milliseconds.
type Overhead struct {
	TokensShare float64 `json:"tokens_share"`
	HookMsP99   int     `json:"hook_ms_p99"`
}

// Defaults are the budget until `[budgets] skein_overhead` sets one:
// 3 percent of tokens and 300 ms at the hook's p99.
//
// Both numbers are placeholders (tokens_share
// 0.03, hook_ms_p99 300) and no more: nobody has measured what skein
// should cost. They are here, in one place, so that a table replaces them
// without a change to the view.
func Defaults() Overhead {
	return Overhead{TokensShare: 0.03, HookMsP99: 300}
}
