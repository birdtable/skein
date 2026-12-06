// Package budget is the rule a budget key holds a spend to.
// It reads nothing: the caller hands in the budget and what was spent.
package budget

import (
	"fmt"

	"github.com/birdtable/skein/internal/domain/budget/contract"
)

// WarnAt is the share of a budget, in percent, from which it warns.
const WarnAt = 80

// Verdict is spend held to b: ok under WarnAt percent or with no budget set,
// warn from it, and refuse only where b's mode is refuse and the budget is
// spent. An unread spend is never ok: under refuse it refuses, naming what
// could not be read, and under warn it goes ahead, unread, never 0.
func Verdict(spend contract.Spend, b contract.Budget) contract.Decision {
	if b.Limit <= 0 {
		return contract.Decision{Verdict: contract.OK, Reason: "no budget set"}
	}
	if spend.Unread != "" {
		if b.Mode == contract.Refuse {
			return contract.Decision{Verdict: contract.UnreadRefused, Reason: "the spend could not be read, so the start is refused: " + spend.Unread}
		}
		return contract.Decision{Verdict: contract.Unread, Reason: "the spend could not be read: " + spend.Unread}
	}
	pct := spend.Used * 100 / b.Limit
	used := fmt.Sprintf("%d of %d, %d%%", spend.Used, b.Limit, pct)
	switch {
	case b.Mode == contract.Refuse && spend.Used >= b.Limit:
		return contract.Decision{Verdict: contract.Refused, Reason: "the budget is spent: " + used}
	case spend.Used*100 >= b.Limit*WarnAt:
		return contract.Decision{Verdict: contract.Warning, Reason: "past the warning: " + used}
	}
	return contract.Decision{Verdict: contract.OK, Reason: used}
}
