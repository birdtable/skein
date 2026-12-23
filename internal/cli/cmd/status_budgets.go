package cmd

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/watch"
)

// statusBudgets is what status reads of the budgets: Budgets, a line for
// each agent or open item at warn_at of its budget or past it, which
// status and the morning report print and which stop nothing, and the
// usage report each round of the Engine's worker tells the item budgets from.
type statusBudgets struct {
	Budgets []string `json:"budgets,omitempty"`
	usage   usage.Report
}

// markBudgets reads skein usage's report for the roster file into r, for a
// fleet on the Engine's list. What it could not read is said in r.Unread:
// unread, never a fleet under every budget.
func markBudgets(ctx context.Context, d paths.Dirs, file string, r *StatusReport) {
	if handed, err := statusread.OnList(ctx, Engine.List, d.State, r.Project); err != nil || !handed {
		return // a fleet not on the Engine's list reads nothing; the list's error is markEngine's to say
	}
	u, asked, err := usage.WhereBudgeted(ctx, file, d, EngineUsage, fleetNow())
	if err == nil && !asked {
		return // no budget is set, so none is shown and the Engine's month is not asked for
	}
	r.Unread = append(r.Unread, usage.Unsaid(u, err)...)
	r.usage, r.Budgets = u, usage.Warnings(u)
}

// printWarnings prints what status could not read, the clones out of sync
// or unarmed, the roster's clone behind its origin, its missing tiers and the budgets past
// warn_at.
func printWarnings(r StatusReport) {
	printEach(con.Note, "not read: ", r.Unread)
	printEach(con.Attn, "not synced: ", r.Sync)
	if r.Tiers != "" {
		con.Info("%s", con.Attn(r.Tiers))
	}
	printEach(con.Attn, "hooks: ", r.Unarmed)
	printEach(con.Attn, "", slices.DeleteFunc([]string{r.Roster, r.OrcaDown, r.NotKept, r.RunLog, r.ForgeLimit, r.Channel, r.Notices, statusread.RuntimeDrift(context.Background())}, func(s string) bool { return s == "" })) //nolint:forbidigo // as ReadStatus: the command has no context of its own
	printEach(con.Attn, "budget: ", r.Budgets)
}

// budgetFindings are a round's findings for st's open items at warn_at of
// their per_item, each told to its agent's lead: a roster agent's parent,
// an instance's the agent that ran it.
func budgetFindings(ctx context.Context, st StatusReport) []watch.Finding {
	var items []watch.ItemSpend
	parent := func(agent string) (string, bool) {
		in, ok := readInstance(ctx, st.dirs, st.Project, agent)
		return in.Parent, ok
	}
	for _, it := range usage.Leads(st.usage.Items, parent) {
		items = append(items, watch.ItemSpend{Agent: it.Agent, Lead: it.Lead, Item: it.Item, Tokens: it.Tokens,
			Budget: it.Budget.Tokens, WarnAt: it.WarnAt, Verdict: it.Verdict})
	}
	return watch.AssessBudgets(items)
}
