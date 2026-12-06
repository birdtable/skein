package budget

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/budget/contract"
)

// A spend under 80% of its budget is ok, from 80% it warns, and over 100%
// it warns under warn and refuses under refuse; no budget set is ok; an
// unread spend is never ok: unread under warn, which goes ahead, and
// unread-refuse under refuse, which fails the start naming what
// could not be read, since an unread
// reading is never taken as 0.
//
// What it costs when this fails: an agent spends past a refuse budget and
// starts again, the lead is told a budget is fine at exactly 80%, or a spend
// nobody could read lets a refuse key's start through.
func TestVerdict(t *testing.T) {
	warn := contract.Budget{Limit: 1000, Mode: contract.Warn}
	refuse := contract.Budget{Limit: 1000, Mode: contract.Refuse}
	unread := contract.Spend{Unread: "the index has no rows for today"}
	for _, c := range []struct {
		name   string
		spend  contract.Spend
		budget contract.Budget
		want   contract.Verdict
	}{
		{"79%", contract.Spend{Used: 790}, warn, contract.OK},
		{"exactly 80%", contract.Spend{Used: 800}, warn, contract.Warning},
		{"80% under refuse", contract.Spend{Used: 800}, refuse, contract.Warning},
		{"101% under warn", contract.Spend{Used: 1010}, warn, contract.Warning},
		{"101% under refuse", contract.Spend{Used: 1010}, refuse, contract.Refused},
		{"exactly spent under refuse", contract.Spend{Used: 1000}, refuse, contract.Refused},
		{"unset", contract.Spend{Used: 5000}, contract.Budget{Mode: contract.Refuse}, contract.OK},
		{"unread under warn", unread, warn, contract.Unread},
		{"unread under refuse", unread, refuse, contract.UnreadRefused},
	} {
		d := Verdict(c.spend, c.budget)
		if d.Verdict != c.want {
			t.Errorf("%s: %s (%s), want %s", c.name, d.Verdict, d.Reason, c.want)
		}
	}
	d := Verdict(unread, refuse)
	if !d.Verdict.Refuses() || !strings.Contains(d.Reason, "the index has no rows for today") {
		t.Errorf("an unread spend under refuse refuses naming what could not be read, exit 69: %+v", d)
	}
	if Verdict(unread, warn).Verdict.Refuses() || Verdict(contract.Spend{Used: 1010}, warn).Verdict.Refuses() {
		t.Error("a warn key refused a start")
	}
}
