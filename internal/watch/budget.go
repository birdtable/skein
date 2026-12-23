package watch

// An agent's work item at warn_at of its per_item budget (#346): its lead is
// told once, through its inbox and never a person's channel (ruling 84),
// with the item, its spend and the budget, and the told note writes a
// budget.warned ledger line. It stops nothing: the lead decides whether to
// split the item.

import (
	"context"
	"fmt"
	"strings"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ItemBudget is an item budget's finding.
const ItemBudget = "near its item budget"

// An ItemSpend is an agent's tokens on one open work item against its
// per_item: Verdict is domain/budget's, warn or past when told.
type ItemSpend struct {
	Agent, Lead, Item string
	Tokens, Budget    int64
	WarnAt            int
	Verdict           string
}

// AssessBudgets is a finding for each item whose verdict is warn or past,
// told to its agent's lead: none for an item with no budget, an unread
// spend or an agent skein did not start, whose verdict is none of those,
// and none for an agent whose lead is the operator, whose channel this is
// not.
func AssessBudgets(items []ItemSpend) []Finding {
	var out []Finding
	for _, it := range items {
		if (it.Verdict != "warn" && it.Verdict != "past") || it.Budget <= 0 || it.Lead == "" || it.Lead == formation.Operator {
			continue
		}
		out = append(out, Finding{Agent: it.Agent, Kind: ItemBudget, Lead: it.Lead, Item: it.Item, ItemBudget: it.Budget,
			Detail: fmt.Sprintf("%s has spent %d tokens of its %d item budget, %d%%, past the warning at %d%%: you decide whether to split it",
				it.Item, it.Tokens, it.Budget, it.Tokens*100/it.Budget, it.WarnAt)})
	}
	return out
}

// budgetKept is whether key is an item budget's: its rows stay open while
// the notices keep them, so an item is told once whatever a round reads.
func budgetKept(key string) bool {
	_, rest, ok := strings.Cut(key, "|")
	return ok && strings.HasPrefix(rest, ItemBudget+"|")
}

// warned writes a budget.warned line for each item budget told to its lead
// in out.
func warned(ctx context.Context, project string, out []Sent, now time.Time, d Deps) {
	if d.Ledger == nil {
		return
	}
	for _, s := range out {
		f := s.Finding
		if f.Kind != ItemBudget || s.Err != "" || s.To != f.Lead {
			continue
		}
		_ = d.Ledger.AppendLedger(ctx, project, spec.LedgerEntry{At: now, Agent: f.Agent, Action: spec.LedgerBudgetWarned, //nolint:errcheck // the note is posted; the line is its record
			Ticket: f.Item, Reason: f.Detail})
	}
}
