//go:build cgo

package store

import "testing"

// usageOrder orders a usage view's rows the same in every dialect, a NULL
// project or agent first.
const usageOrder = " ORDER BY coalesce(project, ''), coalesce(agent, ''), "

// Question 3: where an agent's tokens go, by the kind of action that spent
// them. Over the ticket data set, builder-2's replies (its calls with no tool
// call) keep their own output and the next call's fresh input, its two Agent
// calls are tool_kinds' spawn, and its Read, which the fixture does not class,
// is unclassed and named; a session no agent claims is its own row. Each row
// is one model and effort, the calls' own, NULL where a call recorded none.
//
// What it costs when this fails: skein fleet usage puts a night's tokens on the
// wrong kind, or drops the replies and every tool the seed leaves out.
func TestQuestion3TokensByKind(t *testing.T) {
	t.Parallel()
	db := viewDB(t, workViews, "call_cost_v", "action_cost_v", "kind_tokens_v")
	golden(t, db, workViews, "kind_tokens_v", "SELECT * FROM kind_tokens_v"+usageOrder+"kind, coalesce(tool, ''), coalesce(model, ''), coalesce(effort, '')")
}

// Question 6: how much of each agent's input the cache served, by model,
// and whether a call was answered by another model than it asked for:
// builder-2's m-z call asked for m-a, its m-a calls asked for what they got
// or recorded no ask, and a model no call recorded an ask for says nothing,
// NULL and not 0.
//
// What it costs when this fails: skein fleet usage shows a cache rate over calls
// it did not read, or calls a silent model swap none, or calls every model
// with no recorded ask a swap.
func TestQuestion6CacheEfficiency(t *testing.T) {
	t.Parallel()
	db := viewDB(t, workViews, "cache_efficiency_v")
	golden(t, db, workViews, "cache_efficiency_v", "SELECT * FROM cache_efficiency_v"+usageOrder+"coalesce(model, '')")
}
