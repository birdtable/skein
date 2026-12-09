package budget

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/budget/contract"
)

// A spend under the warning is ok, from warn_at (80% when [budgets] sets
// none) it warns, and once the budget is spent it is past, which warns and
// stops nothing; no budget set is ok; an unread spend is never ok: it is
// unread, naming what could not be read, never taken as 0.
//
// What it costs when this fails: the lead is told a budget is fine at
// exactly its warning, a roster's warn_at is ignored, or a spend nobody
// could read reads as fine.
func TestVerdict(t *testing.T) {
	t.Parallel()
	b := contract.Budget{Limit: 1000}
	at90 := contract.Budget{Limit: 1000, WarnAt: 90}
	unread := contract.Spend{Unread: "the store has no rows for today"}
	for _, c := range []struct {
		name   string
		spend  contract.Spend
		budget contract.Budget
		want   contract.Verdict
	}{
		{"79%", contract.Spend{Used: 790}, b, contract.OK},
		{"exactly 80%", contract.Spend{Used: 800}, b, contract.Warning},
		{"80% under warn_at 90", contract.Spend{Used: 800}, at90, contract.OK},
		{"90% under warn_at 90", contract.Spend{Used: 900}, at90, contract.Warning},
		{"exactly spent", contract.Spend{Used: 1000}, b, contract.Past},
		{"101%", contract.Spend{Used: 1010}, b, contract.Past},
		{"unset", contract.Spend{Used: 5000}, contract.Budget{}, contract.OK},
		{"unread", unread, b, contract.Unread},
	} {
		if d := Verdict(c.spend, c.budget); d.Verdict != c.want {
			t.Errorf("%s: %s (%s), want %s", c.name, d.Verdict, d.Reason, c.want)
		}
	}
	if d := Verdict(unread, b); !strings.Contains(d.Reason, "the store has no rows for today") {
		t.Errorf("an unread spend names what could not be read: %+v", d)
	}
}
