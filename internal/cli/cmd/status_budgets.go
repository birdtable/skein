package cmd

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// statusBudgets is what status reads of the budgets: Budgets, a line for
// each agent or open item at warn_at of its budget or past it, which
// status and the morning report print and which stop nothing, and the
// usage report the watch tells the item budgets from.
type statusBudgets struct {
	Budgets []string `json:"budgets,omitempty"`
	usage   usage.Report
}

// markBudgets reads skein usage's report for the roster file into r, for a
// fleet on the Engine's list. What it could not read is said in r.Unread:
// unread, never a fleet under every budget.
func markBudgets(ctx context.Context, d paths.Dirs, file string, r *StatusReport) {
	if handed, err := statusread.OnList(Engine.List, d.State, r.Project); err != nil || !handed {
		return // a fleet not on the Engine's list reads nothing; the list's error is markEngine's to say
	}
	var engine spec.EngineUsage
	if EngineUsage != nil {
		engine = EngineUsage(d.State)
	}
	u, err := usage.Of(ctx, file, d, engine, fleetNow())
	switch {
	case err != nil:
		r.Unread = append(r.Unread, "budgets: the roster's config: "+err.Error())
	case u.Unread != "":
		r.Unread = append(r.Unread, "budgets: "+u.Unread)
	}
	r.usage, r.Budgets = u, usage.Warnings(u)
}

// printWarnings prints what status could not read, the clones out of sync
// or unarmed, the roster's clone behind its origin and the budgets past
// warn_at.
func printWarnings(r StatusReport) {
	printEach(con.Note, "not read: ", r.Unread)
	printEach(con.Attn, "not synced: ", r.Sync)
	printEach(con.Attn, "hooks: ", r.Unarmed)
	printEach(con.Attn, "", slices.DeleteFunc([]string{r.Roster, r.Notices, statusread.RuntimeDrift(context.Background())}, func(s string) bool { return s == "" })) //nolint:forbidigo // as ReadStatus: the command has no context of its own
	printEach(con.Attn, "budget: ", r.Budgets)
}

// budgetFindings are the watch's findings for st's open items at warn_at of
// their per_item, each told to its agent's lead: a roster agent's parent,
// an instance's the agent that ran it.
func budgetFindings(st StatusReport) []watch.Finding {
	var items []watch.ItemSpend
	for _, it := range st.usage.Items {
		lead := it.Lead
		if in, ok := readInstance(st.dirs, st.Project, it.Agent); ok && lead == "" {
			lead = in.Parent
		}
		items = append(items, watch.ItemSpend{Agent: it.Agent, Lead: lead, Item: it.Item, Tokens: it.Tokens,
			Budget: it.Budget.Tokens, WarnAt: it.WarnAt, Verdict: it.Verdict})
	}
	return watch.AssessBudgets(items)
}
