// Package budget is the rule a budget key holds a spend to.
// It reads nothing: the caller hands in the budget and what was spent.
package budget

import (
	"fmt"

	"github.com/birdtable/skein/internal/domain/budget/contract"
)

// WarnAt is the share of a budget, in percent, from which it warns when
// [budgets] sets no warn_at: skein's default, defined here alone.
const WarnAt = 80

// Verdict is spend held to b: ok under its warning or with no budget set,
// warn from b's WarnAt percent (WarnAt where b sets none), and past once the
// budget is spent. Nothing it answers stops anything. An unread spend is
// never ok: it is unread, naming what could not be read, never 0.
func Verdict(spend contract.Spend, b contract.Budget) contract.Decision {
	if b.Limit <= 0 {
		return contract.Decision{Verdict: contract.OK, Reason: "no budget set"}
	}
	if spend.Unread != "" {
		return contract.Decision{Verdict: contract.Unread, Reason: "the spend could not be read: " + spend.Unread}
	}
	warnAt := int64(b.WarnAt)
	if warnAt <= 0 {
		warnAt = WarnAt
	}
	pct := spend.Used * 100 / b.Limit
	used := fmt.Sprintf("%d of %d, %d%%", spend.Used, b.Limit, pct)
	switch {
	case spend.Used >= b.Limit:
		return contract.Decision{Verdict: contract.Past, Reason: "past the budget: " + used}
	case spend.Used*100 >= b.Limit*warnAt:
		return contract.Decision{Verdict: contract.Warning, Reason: fmt.Sprintf("past the warning at %d%%: %s", warnAt, used)}
	}
	return contract.Decision{Verdict: contract.OK, Reason: used}
}
